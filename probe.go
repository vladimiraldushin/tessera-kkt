package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
	"time"
	"unicode"
)

// ШТРИХ-М 2.0. Только синхронизация и FC (тип устройства).
func crc(b []byte) uint16 {
	c := uint16(0xffff)
	for _, v := range b {
		c ^= uint16(v) << 8
		for i := 0; i < 8; i++ {
			if c&0x8000 != 0 {
				c = c<<1 ^ 0x1021
			} else {
				c <<= 1
			}
		}
	}
	return c
}

var le = binary.LittleEndian

func frame(payload []byte) []byte {
	b := le.AppendUint16(nil, uint16(len(payload)))
	b = append(b, payload...)
	b = le.AppendUint16(b, crc(b))
	out := []byte{0x8f}
	for _, v := range b {
		switch v {
		case 0x8f:
			out = append(out, 0x9f, 0x81)
		case 0x9f:
			out = append(out, 0x9f, 0x83)
		default:
			out = append(out, v)
		}
	}
	return out
}

var invalid = errors.New("invalid frame")

func readFrame(r *bufio.Reader) ([]byte, error) {
	v, e := r.ReadByte()
	if e != nil {
		return nil, e
	}
	if v != 0x8f {
		return nil, invalid
	}
	b := make([]byte, 0, 256)
	for n := 2; len(b) < n; {
		v, e = r.ReadByte()
		if e != nil {
			return nil, e
		}
		switch v {
		case 0x8f:
			return nil, invalid
		case 0x9f:
			v, e = r.ReadByte()
			if e != nil {
				return nil, e
			}
			switch v {
			case 0x81:
				v = 0x8f
			case 0x83:
				v = 0x9f
			default:
				return nil, invalid
			}
		}
		b = append(b, v)
		if len(b) == 2 {
			n = int(le.Uint16(b)) + 4
			if n < 6 {
				return nil, invalid
			}
		}
	}
	if crc(b[:len(b)-2]) != le.Uint16(b[len(b)-2:]) {
		return nil, invalid
	}
	return b[2 : len(b)-2], nil
}

func model(raw []byte) string {
	const upper = "ЂЃ‚ѓ„…†‡€‰Љ‹ЊЌЋЏђ‘’“”•–—�™љ›њќћџ ЎўЈ¤Ґ¦§Ё©Є«¬-®Ї°±Ііґµ¶·ё№є»јЅѕїАБВГДЕЖЗИЙКЛМНОПРСТУФХЦЧШЩЪЫЬЭЮЯабвгдежзийклмнопрстуфхцчшщъыьэюя"
	table := []rune(upper)
	var b strings.Builder
	for _, v := range raw {
		if v == 0 || b.Len() > 150 {
			break
		}
		ch := rune(v)
		if v >= 128 {
			ch = table[int(v)-128]
		}
		if unicode.IsLetter(ch) || unicode.IsDigit(ch) || strings.ContainsRune(" ._()-/", ch) {
			b.WriteRune(ch)
		}
	}
	return strings.TrimSpace(b.String())
}
func identify(c io.ReadWriter) (string, string) {
	r := bufio.NewReader(c)
	if _, e := c.Write(frame(nil)); e != nil {
		return "", "Не удалось отправить запрос связи. Повторите проверку."
	}
	// Ответ синхронизации может содержать данные предыдущей операции.
	// Читаем только номер пакета. Не выводим и не сохраняем содержимое.
	first, e := readFrame(r)
	if e != nil {
		if errors.Is(e, invalid) {
			return "", "Порт доступен, но ответ не соответствует протоколу ШТРИХ-М 2.0. Сверьте адрес кассы."
		}
		return "", "Порт доступен. Касса не ответила на запрос связи. Проверьте, что работает «Кассовое ядро» и касса свободна."
	}
	next := le.Uint16(first) + 1
	if _, e = c.Write(frame(append(le.AppendUint16(nil, next), 0xfc))); e != nil {
		return "", "Связь прервалась перед запросом модели. Повторите проверку."
	}
	reply, e := readFrame(r)
	if e != nil || len(reply) < 4 || le.Uint16(reply) != next || reply[2] != 0xfc {
		return "", "Касса ответила на запрос связи, но модель не подтверждена. Повторите проверку, когда касса свободна."
	}
	if reply[3] != 0 {
		return "", fmt.Sprintf("Касса ответила. При запросе модели получена ошибка %02X. Передайте результат специалисту.", reply[3])
	}
	if len(reply) < 10 {
		return "", "Получен неполный ответ о модели. Передайте результат специалисту."
	}
	name := model(reply[10:])
	details := fmt.Sprintf("Код модели %d. Версия протокола устройства %d.%d.", reply[8], reply[6], reply[7])
	if name == "" {
		return "", "Связь есть. Название модели не передано. " + details
	}
	return name, details
}

func check(input string) string {
	addr, e := netip.ParseAddr(strings.TrimSpace(input))
	if e != nil || !addr.Is4() || !addr.IsPrivate() || addr.As4()[3] == 255 {
		return "Введите локальный адрес кассы из четырёх чисел через точку. Не добавляйте порт или адрес сайта."
	}
	c, e := net.DialTimeout("tcp4", netip.AddrPortFrom(addr, 12345).String(), 5*time.Second)
	if e != nil {
		return "Нет соединения с портом 12345. Проверьте адрес, питание кассы и подключение обоих устройств к одной сети."
	}
	defer c.Close()
	if c.SetDeadline(time.Now().Add(10*time.Second)) != nil {
		return "Не удалось начать проверку. Повторите попытку."
	}
	name, message := identify(c)
	if name == "" {
		return message
	}
	return report(addr, name, message)
}
