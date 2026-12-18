package main

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"io"
	"strings"
	"testing"
)

func vector(s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}
func TestProbe(t *testing.T) {
	const sync = "8f02008e003f51"
	const ok = "8f1a009f8100fc00000102100400d8d2d0c8d52dd1ccc0d0d2cfced12dd40ee4"
	for _, tc := range []struct {
		input, result string
		fc            bool
	}{
		{sync + ok, "ШТРИХ-СМАРТПОС-Ф", true},
		{sync + "8f04009f8100fc33fb51", "ошибка 33", true},
		{sync + sync, "модель не подтверждена", true},
		{sync + ok[:len(ok)-2] + "00", "модель не подтверждена", true},
		{"8f02008e003f50", "не соответствует", false},
		{"8f029f01", "не соответствует", false},
		{"", "не ответила", false},
	} {
		var sent bytes.Buffer
		name, msg := identify(struct {
			io.Reader
			io.Writer
		}{bytes.NewReader(vector(tc.input)), &sent})
		got := name + " " + msg
		expected := "8f00000f1d"
		if tc.fc {
			expected += "8f03009f8100fc26c6"
		}
		if !strings.Contains(got, tc.result) || !bytes.Equal(vector(expected), sent.Bytes()) {
			t.Errorf("%s: %s / %x", tc.input, got, sent.Bytes())
		}
	}
}
func TestEscapes(t *testing.T) {
	if crc([]byte("123456789")) != 0x29b1 {
		t.Fatal("CRC")
	}
	for i := 0; i <= 65535; i++ {
		b := le.AppendUint16(nil, uint16(i))
		out, e := readFrame(bufio.NewReader(bytes.NewReader(frame(b))))
		if e != nil || !bytes.Equal(out, b) {
			t.Fatal(i)
		}
	}
}
func TestNoExternal(t *testing.T) {
	for _, s := range []string{"", "8.8.8.8", "localhost", "192.168.1.255", "127.0.0.1", "192.168.1.2:80", "10.0.0.0/8"} {
		if !strings.HasPrefix(check(s), "Введите") {
			t.Fatal(s)
		}
	}
}
