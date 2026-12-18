package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Item struct {
	Name            string
	Price, Discount int64
}

func (i Item) net() int64 { return i.Price - i.Discount }

type Event struct {
	ID          string
	Seq         int
	At          time.Time
	Op          string
	Shift, Sale int
	Items       []Item
	Total       int64
	Card        bool
	Device      int
	VAT, Tax    int
	Status      string
	Doc         int
}
type Request struct {
	Op       string
	Revision int
	Sale     int
	Items    []Item
	Amounts  []int64
	Card     bool
	Confirm  string
}
type Journal struct {
	Events     []Event
	Shift      int
	Cash, Card int64
	Remaining  map[int][]int64
	Pending    *Event
}

func load(dir string) (Journal, error) {
	j := Journal{Remaining: map[int][]int64{}}
	for seq := 1; ; seq++ {
		buf, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("%09d.json", seq)))
		if errors.Is(err, os.ErrNotExist) {
			files, err := filepath.Glob(filepath.Join(dir, "*.json"))
			if err != nil || len(files) != seq-1 {
				return j, errors.New("Нарушена последовательность журнала")
			}
			return j, nil
		}
		var e Event
		if err != nil || json.Unmarshal(buf, &e) != nil || e.Seq != seq || e.ID == "" {
			return j, errors.New("Не удалось прочитать журнал операций")
		}
		j.Events = append(j.Events, e)
		if e.Status == "pending" {
			j.Pending = &e
			return j, nil
		}
		if e.Status != "done" {
			return j, errors.New("Неизвестное состояние операции")
		}
		sign := int64(1)
		switch e.Op {
		case "open":
			j.Shift = e.Seq
			j.Cash = 0
			j.Card = 0
		case "close":
			j.Shift = 0
		case "sale":
			for _, line := range e.Items {
				j.Remaining[seq] = append(j.Remaining[seq], line.net())
			}
		case "refund":
			sign = -1
			left := j.Remaining[e.Sale]
			if len(left) != len(e.Items) {
				return j, errors.New("Возврат без исходного чека")
			}
			for k, line := range e.Items {
				left[k] -= line.net()
				if left[k] < 0 {
					return j, errors.New("Превышена сумма возврата")
				}
			}
		default:
			return j, errors.New("Неизвестная операция")
		}
		if e.Card {
			j.Card += sign * e.Total
		} else {
			j.Cash += sign * e.Total
		}
	}
}

func prepare(j Journal, r Request) (Event, error) {
	var e Event
	fail := func(s string) (Event, error) { return Event{}, errors.New(s) }
	if j.Pending != nil {
		return fail("Сначала проверьте результат предыдущей операции.")
	}
	if r.Revision != len(j.Events) {
		return fail("Журнал изменился. Обновите страницу.")
	}
	e = Event{ID: uuid(), Op: r.Op, Seq: r.Revision + 1, At: time.Now().UTC(), Shift: j.Shift, Status: "done"}
	if r.Op == "open" && j.Shift == 0 {
		e.Shift = e.Seq
		return e, nil
	}
	if j.Shift == 0 {
		return fail("Сначала откройте смену.")
	}
	switch r.Op {
	case "close":
		return e, nil
	case "sale":
		if len(r.Items) == 0 || len(r.Items) > 60 {
			return fail("Добавьте от 1 до 60 услуг.")
		}
		e.Card = r.Card
		for _, line := range r.Items {
			line.Name = strings.TrimSpace(line.Name)
			if len([]rune(line.Name)) > 100 || line.Name == "" || strings.ContainsAny(line.Name, "\r\n\x00") || line.Price < 1 || line.Price > 100000000 || line.Discount < 0 || line.Discount >= line.Price {
				return fail("Проверьте названия, цены и скидки.")
			}
			e.Items = append(e.Items, line)
			e.Total += line.net()
		}
	case "refund":
		left := j.Remaining[r.Sale]
		if len(left) == 0 || len(left) != len(r.Amounts) {
			return fail("Проверьте исходный чек.")
		}
		origin := j.Events[r.Sale-1]
		e.Card = origin.Card
		e.Sale = r.Sale
		for k, v := range r.Amounts {
			if v < 0 || v > left[k] {
				return fail("Сумма возврата превышает остаток по услуге.")
			}
			e.Items = append(e.Items, Item{Name: origin.Items[k].Name, Price: v})
			e.Total += v
		}
	default:
		return fail("Операция недоступна.")
	}
	if e.Total <= 0 || e.Total > 100000000 {
		return fail("Укажите сумму от 1 копейки до 1 000 000 рублей.")
	}
	return e, nil
}

// Persist the intent before a device can receive a command. A torn write
// blocks further commands instead of silently replaying a possibly paid sale.
func save(dir string, e Event, replace bool) error {
	name := filepath.Join(dir, fmt.Sprintf("%09d.json", e.Seq))
	path := name
	if replace {
		path += "." + uuid() + ".tmp"
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	err = json.NewEncoder(f).Encode(e)
	if err == nil {
		err = f.Sync()
	}
	if ce := f.Close(); err == nil {
		err = ce
	}
	if err == nil && replace {
		err = os.Rename(path, name)
	}
	return err
}
