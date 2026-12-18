package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

func uuid() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

type Device struct {
	NumDevice                           int
	NameDevice, IdTypeDevice, KktNumber string
}
type Answer struct {
	Status                            *int
	Error, IdCommand, Command, QRCode string
	NumDevice, CheckNumber            int
	ListUnit                          []Device
}
type Client struct{ HTTP *http.Client }

func client() Client {
	return Client{&http.Client{Timeout: 45 * time.Second, Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func (c Client) request(req *http.Request, v any) error {
	res, err := c.HTTP.Do(req)
	if err != nil {
		return errors.New("Нет связи с сервисом. Проверьте подключение и сертификат сервера.")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("Сервис вернул код %d. Проверьте права подключения.", res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(v)
}
func (c Client) kkm(payload map[string]any) (Answer, error) {
	var out Answer
	body, err := json.Marshal(payload)
	if err != nil {
		return out, err
	}
	req, _ := http.NewRequest("POST", "http://127.0.0.1:5893/Execute", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if user := os.Getenv("KKM_USER"); user != "" {
		req.SetBasicAuth(user, os.Getenv("KKM_PASSWORD"))
	}
	if err = c.request(req, &out); err != nil {
		return out, err
	}
	if out.Status == nil || *out.Status != 0 || out.Error != "" {
		return out, errors.New("KkmServer не подтвердил выполнение. Проверьте журнал кассы.")
	}
	return out, nil
}
func (c Client) list() ([]Device, error) {
	result, err := c.kkm(map[string]any{"Command": "List", "NumDevice": 0, "IdCommand": uuid()})
	return result.ListUnit, err
}
func (c Client) evotor(token string) (string, error) {
	if strings.TrimSpace(token) == "" {
		return "", errors.New("Укажите токен приложения Эвотора.")
	}
	req, _ := http.NewRequest("GET", "https://api.evotor.ru/devices", nil)
	req.Header.Set("Authorization", token)
	req.Header.Set("Accept", "application/vnd.evotor.v2+json")
	var res struct {
		Items *[]struct {
			Name    string
			Model   string `json:"device_model"`
			Version string `json:"firmware_version"`
		}
		Paging struct {
			Next string `json:"next_cursor"`
		}
	}
	if err := c.request(req, &res); err != nil {
		return "", err
	}
	if res.Items == nil {
		return "", errors.New("Облако не вернуло список терминалов.")
	}
	var lines []string
	for _, dev := range *res.Items {
		lines = append(lines, fmt.Sprintf("%s · Эвотор %s · ПО %s", dev.Name, dev.Model, dev.Version))
	}
	if res.Paging.Next != "" {
		lines = append(lines, "Показана первая страница списка.")
	}
	if len(lines) == 0 {
		return "Нет доступных терминалов.", nil
	}
	return strings.Join(lines, "\n"), nil
}

// Opt-in bench mode for a dedicated training register. No acquiring.
type Bench struct {
	Device                      int
	Serial, Cashier, CashierINN string
	VAT, Tax                    *int
}

func (b Bench) valid() bool {
	if b.Device < 1 || b.Device > 999 || len(b.Serial) < 3 || len(b.Serial) > 32 || strings.Trim(b.Serial, "0123456789") != "" || strings.TrimSpace(b.Cashier) == "" || b.VAT == nil || b.Tax == nil {
		return false
	}
	if len(b.CashierINN) != 12 || strings.Trim(b.CashierINN, "0123456789") != "" {
		return false
	}
	switch *b.Tax {
	case 0, 1, 2, 4, 5:
	default:
		return false
	}
	switch *b.VAT {
	case -1, 0, 5, 7, 10, 22:
		return true
	}
	return false
}
func money(c int64) json.Number { return json.Number(fmt.Sprintf("%d.%02d", c/100, c%100)) }
func (b Bench) payload(e Event) map[string]any {
	p := map[string]any{"IdCommand": e.ID, "NumDevice": b.Device, "KktNumber": b.Serial, "CashierName": b.Cashier, "CashierVATIN": b.CashierINN, "Timeout": 30}
	switch e.Op {
	case "open":
		p["Command"] = "OpenShift"
	case "close":
		p["Command"] = "CloseShift"
	case "sale", "refund":
		p["Command"] = "RegisterCheck"
		p["TypeCheck"] = 0
		if e.Op == "refund" {
			p["TypeCheck"] = 1
		}
		p["IsFiscalCheck"] = true
		p["PayByProcessing"] = false
		p["TaxVariant"] = *b.Tax
		p["Cash"] = 0
		p["ElectronicPayment"] = 0
		if e.Card {
			p["ElectronicPayment"] = money(e.Total)
		} else {
			p["Cash"] = money(e.Total)
		}
		var rows []map[string]any
		for _, i := range e.Items {
			if i.net() == 0 {
				continue
			}
			rows = append(rows, map[string]any{"Register": map[string]any{"Name": i.Name, "Quantity": 1, "Price": money(i.Price), "Amount": money(i.net()), "Tax": *b.VAT, "SignMethodCalculation": 4, "SignCalculationObject": 4}})
		}
		p["CheckStrings"] = rows
	}
	return p
}
func (c Client) verify(b Bench) error {
	units, err := c.list()
	if err != nil {
		return err
	}
	for _, d := range units {
		if d.NumDevice == b.Device && d.KktNumber == b.Serial {
			return nil
		}
	}
	return errors.New("Номер кассы не совпал. Операция остановлена.")
}
func (c Client) finish(dir string, b Bench, e Event, reconcile bool) error {
	cmd := b.payload(e)
	payload := cmd
	if reconcile {
		payload = map[string]any{"Command": "GetRezult", "IdCommand": e.ID}
	}
	res, err := c.kkm(payload)
	if err != nil || res.NumDevice != b.Device || !strings.EqualFold(res.IdCommand, e.ID) || res.Command != cmd["Command"] || res.CheckNumber < 1 {
		return errors.New("Результат не подтверждён. Сверьте документ на кассе и запросите результат. Повторная отправка заблокирована.")
	}
	e.Doc = res.CheckNumber
	e.Status = "done"
	return save(dir, e, true)
}
