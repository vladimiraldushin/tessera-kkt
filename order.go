package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type Order struct{ Number, Device, Android, Email, VAT string }

var orderNumber = regexp.MustCompile("^[0-9A-Za-z-]{1,48}$")

// Prechecks are drafts for Mobile Cashier. Never book one as a paid sale.
func (a *App) order(o Order, token string, items []Item, card bool) (string, error) {
	if a.Bench != nil || !a.Orders {
		return "", errors.New("Передача заказов выключена.")
	}
	email, err := mail.ParseAddress(o.Email)
	if err != nil || email.Address != o.Email || len(o.Email) > 64 || !orderNumber.MatchString(o.Number) || strings.TrimSpace(o.Android) == "" || strings.TrimSpace(o.Device) == "" || strings.TrimSpace(token) == "" {
		return "", errors.New("Проверьте номер заказа, адрес почты и параметры подключения.")
	}
	switch o.VAT {
	case "NO_VAT", "VAT_0", "VAT_5", "VAT_7", "VAT_10":
	default:
		return "", errors.New("Выберите ставку НДС.")
	}
	e, err := prepare(Journal{Shift: 1}, Request{Op: "sale", Items: items})
	if err != nil {
		return "", err
	}
	positions := []map[string]any{}
	for _, line := range e.Items {
		positions = append(positions, map[string]any{"position_uuid": uuid(), "type": "SERVICE", "name": line.Name, "price": money(line.Price), "priceWithDiscount": money(line.net()), "quantity": 1, "measureName": "шт", "tax": o.VAT, "settlement_method_type": "FULL"})
	}
	method := "CASH"
	if card {
		method = "ELECTRON"
	}
	raw, err := json.Marshal(map[string]any{"operation_type": "SELL", "receipt_uuid": e.ID, "device_id": o.Device, "order_number": o.Number, "positions": positions, "payment_type": method, "client_email": o.Email, "should_print_receipt": true, "editable": false})
	if err != nil {
		return "", err
	}
	req, _ := http.NewRequest("POST", "https://mobcashier.evotor.ru/api/v1/orders/create", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("AndroidId", o.Android)
	req.Header.Set("Content-Type", "application/json")
	// Persistent reservation, no token, address, phone or email in this file.
	path := filepath.Join(a.Dir, "order-"+strings.ToLower(o.Number)+".txt")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", errors.New("Номер занят или журнал недоступен. Сначала сверьте заказ на терминале.")
	}
	defer f.Close()
	if _, err = f.WriteString(e.ID + "\n"); err != nil || f.Sync() != nil {
		return "", errors.New("Не удалось сохранить номер заказа.")
	}
	res, err := a.Client.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("Ответ не получен. Проверьте заказ %s на терминале. Не отправляйте повторно.", o.Number)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", fmt.Errorf("Ответ Эвотора %d. Сверьте заказ %s на терминале.", res.StatusCode, o.Number)
	}
	return "Заказ " + o.Number + " передан. Завершите оплату в «Мобильном кассире».", nil
}
