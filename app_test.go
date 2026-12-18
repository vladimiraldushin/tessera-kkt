package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func must(t *testing.T, a *App, req Request) Journal {
	t.Helper()
	j, err := a.execute(req)
	if err != nil {
		t.Fatal(err)
	}
	return j
}
func TestJournal(t *testing.T) {
	a := &App{Dir: t.TempDir()}
	sale := Request{Op: "sale", Revision: 1, Items: []Item{{"A", 330000, 99000}, {"B", 320000, 96000}, {"C", 50000, 15000}}}
	if _, err := a.execute(sale); err == nil {
		t.Fatal("closed")
	}
	must(t, a, Request{Op: "open"})
	j := must(t, a, sale)
	if j.Cash != 490000 || j.Card != 0 {
		t.Fatal(j)
	}
	if _, err := a.execute(sale); err == nil {
		t.Fatal("duplicate")
	}
	must(t, a, Request{Op: "close", Revision: 2})
	must(t, a, Request{Op: "open", Revision: 3})
	r := Request{Op: "refund", Sale: 2, Revision: 4, Amounts: []int64{100000, 0, 35000}}
	j = must(t, a, r)
	if j.Cash != -135000 || j.Remaining[2][0] != 131000 {
		t.Fatal(j)
	}
	r.Revision++
	if _, err := a.execute(r); err == nil {
		t.Fatal("excess")
	}
	r.Amounts = []int64{131000, 224000, 0}
	j = must(t, &App{Dir: a.Dir}, r)
	if j.Cash != -490000 {
		t.Fatal(j)
	}
}
func TestRace(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); a := App{Dir: dir}; a.execute(Request{Op: "open"}) }()
	}
	wg.Wait()
	j, err := load(dir)
	if err != nil || len(j.Events) != 1 {
		t.Fatal(j, err)
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func response(s string) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(s))}, nil
}
func TestKkm(t *testing.T) {
	tax, vat := 1, -1
	b := Bench{2, "12345", "Test", "000000000000", &vat, &tax}
	if !b.valid() {
		t.Fatal("bench")
	}
	a := App{Dir: t.TempDir(), Bench: &b}
	count := 0
	a.Client.HTTP = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "http://127.0.0.1:5893/Execute" {
			t.Fatal(r.URL)
		}
		var p map[string]any
		json.NewDecoder(r.Body).Decode(&p)
		switch p["Command"] {
		case "List":
			return response(`{"Status":0,"ListUnit":[{"NumDevice":2,"KktNumber":"12345"}]}`)
		case "OpenShift":
			count++
			return nil, io.ErrUnexpectedEOF
		case "GetRezult":
			return response(`{"Status":0,"Command":"OpenShift","NumDevice":2,"CheckNumber":10,"IdCommand":"` + p["IdCommand"].(string) + `"}`)
		default:
			t.Fatal("unexpected")
		}
		return nil, nil
	})}
	if _, err := a.execute(Request{Op: "open"}); err == nil {
		t.Fatal("unconfirmed")
	}
	req := Request{Op: "open", Confirm: b.Serial}
	if _, err := a.execute(req); err == nil {
		t.Fatal("lost reply")
	}
	if _, err := a.execute(req); err == nil {
		t.Fatal("duplicate")
	}
	j := must(t, &a, Request{Op: "reconcile"})
	if j.Shift != 1 || count != 1 || j.Pending != nil {
		t.Fatal(j, count)
	}
	e := Event{Op: "refund", Card: true, Total: 101, Items: []Item{{"A", 101, 0}}}
	p := b.payload(e)
	if p["TypeCheck"] != 1 || p["ElectronicPayment"] != json.Number("1.01") || p["PayByProcessing"] != false {
		t.Fatal(p)
	}
}
func TestCloud(t *testing.T) {
	a := App{Dir: t.TempDir(), Orders: true}
	posts := 0
	a.Client.HTTP = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() == "https://api.evotor.ru/devices" && r.Header.Get("Authorization") == "cloud" {
			return response(`{"items":[{"name":"Demo","device_model":"7_3"}]}`)
		}
		if r.URL.String() != "https://mobcashier.evotor.ru/api/v1/orders/create" || r.Header.Get("Authorization") != "Bearer test" || r.Header.Get("AndroidId") != "sample" {
			t.Fatal("endpoint")
		}
		var p struct {
			Positions []struct{ PriceWithDiscount float64 }
		}
		if json.NewDecoder(r.Body).Decode(&p) != nil || len(p.Positions) != 1 || p.Positions[0].PriceWithDiscount != 1.99 {
			t.Fatal(p)
		}
		posts++
		return response("")
	})}
	if s, err := a.Client.evotor("cloud"); err != nil || !strings.Contains(s, "7_3") {
		t.Fatal(s, err)
	}
	o := Order{"visit-1", "demo", "sample", "buyer@example.org", "NO_VAT"}
	items := []Item{{"test", 200, 1}}
	if _, err := a.order(o, "test", items, false); err != nil {
		t.Fatal(err)
	}
	if _, err := a.order(o, "test", items, false); err == nil || posts != 1 {
		t.Fatal("duplicate")
	}
	buf, _ := os.ReadFile(filepath.Join(a.Dir, "order-visit-1.txt"))
	if len(buf) != 37 || strings.Contains(string(buf), "@") {
		t.Fatal("order journal")
	}
}
func TestGate(t *testing.T) {
	a := App{Dir: t.TempDir(), Secret: "demo", Origin: "http://127.0.0.1:4123"}
	for _, tc := range []struct {
		host, origin, key string
		status            int
	}{
		{a.Origin, a.Origin, "demo", 200}, {a.Origin, a.Origin, "", 403}, {"http://example.org", a.Origin, "demo", 403}, {a.Origin, "http://example.org", "demo", 403},
	} {
		r := httptest.NewRequest("POST", tc.host+"/api", strings.NewReader(`{"Op":"read"}`))
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("X-Session", tc.key)
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatal(w.Code)
		}
	}
}
