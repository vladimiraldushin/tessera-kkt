package main

import (
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed index.html app.js style.css
var ui embed.FS

type App struct {
	Dir, Origin, Secret string
	Orders              bool
	Bench               *Bench
	Client              Client
	mu                  sync.Mutex
}

func (a *App) execute(r Request) (Journal, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	j, err := load(a.Dir)
	if err != nil || r.Op == "read" {
		return j, err
	}
	if r.Op == "reconcile" {
		if j.Pending == nil || a.Bench == nil || j.Pending.Device != a.Bench.Device {
			return j, errors.New("Нет операций для сверки.")
		}
		if err = a.Client.finish(a.Dir, *a.Bench, *j.Pending, true); err != nil {
			return j, err
		}
		return load(a.Dir)
	}
	e, err := prepare(j, r)
	if err != nil {
		return j, err
	}
	if b := a.Bench; b != nil {
		if r.Confirm != b.Serial {
			return j, errors.New("Введите заводской номер учебной кассы для подтверждения.")
		}
		if err = a.Client.verify(*b); err != nil {
			return j, err
		}
		e.Status = "pending"
		e.Device = b.Device
		e.VAT, e.Tax = *b.VAT, *b.Tax
		if e.Op == "refund" {
			origin := j.Events[e.Sale-1]
			if e.VAT != origin.VAT || e.Tax != origin.Tax {
				return j, errors.New("Параметры налогов отличаются от исходного чека. Проверьте профиль.")
			}
		}
	}
	if err = save(a.Dir, e, false); err != nil {
		return j, errors.New("Не удалось записать операцию. Обновите журнал.")
	}
	if a.Bench != nil {
		if err = a.Client.finish(a.Dir, *a.Bench, e, false); err != nil {
			return j, err
		}
	}
	return load(a.Dir)
}
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; object-src 'none'; base-uri 'none'; form-action 'none'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if "http://"+r.Host != a.Origin {
		http.Error(w, "Доступ закрыт", 403)
		return
	}
	if r.Method == "GET" {
		if r.URL.Path == "/app.js" {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		}
		if r.URL.Path == "/style.css" {
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
		}
		switch r.URL.Path {
		case "/", "/app.js", "/style.css":
			http.FileServer(http.FS(ui)).ServeHTTP(w, r)
			return
		}
	}
	if r.Method != "POST" || r.URL.Path != "/api" || r.Header.Get("Origin") != a.Origin || r.Header.Get("X-Session") != a.Secret {
		http.Error(w, "Доступ закрыт", 403)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	var in struct {
		Request
		Order          Order
		Address, Token string
	}
	var out struct {
		State         *Journal
		Orders        bool
		Bench         bool
		Device        int
		Result, Error string
	}
	body := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536))
	body.DisallowUnknownFields()
	var err error
	if body.Decode(&in) != nil || body.Decode(new(any)) != io.EOF {
		err = errors.New("Проверьте данные запроса.")
	} else {
		switch in.Op {
		case "order":
			out.Result, err = a.order(in.Order, in.Token, in.Items, in.Card)
		case "detect":
			out.Result = discover()
		case "identify":
			out.Result = check(in.Address)
		case "evotor":
			out.Result, err = a.Client.evotor(in.Token)
		case "list":
			var devices []Device
			devices, err = a.Client.list()
			if len(devices) == 0 {
				out.Result = "Нет настроенных устройств."
			}
			for _, d := range devices {
				out.Result += fmt.Sprintf("№ %d  %s  %s\n", d.NumDevice, d.NameDevice, d.IdTypeDevice)
			}
		default:
			var j Journal
			j, err = a.execute(in.Request)
			out.State = &j
		}
	}
	out.Orders = a.Orders
	if a.Bench != nil {
		out.Bench = true
		out.Device = a.Bench.Device
	}
	if err != nil {
		var path *os.PathError
		if errors.As(err, &path) {
			out.Error = "Ошибка локального журнала. Проверьте доступ к папке данных."
		} else {
			out.Error = err.Error()
		}
	}
	json.NewEncoder(w).Encode(out)
}
func run() error {
	config := flag.String("bench", "", "Путь к профилю учебной ККТ. Команды поступят на устройство.")
	orders := flag.Bool("orders", false, "Разрешить отправку предварительных чеков в Эвотор")
	flag.Parse()
	root, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	app := &App{Dir: filepath.Join(root, "TesseraKKT", "demo"), Secret: uuid(), Client: client()}
	app.Orders = *orders
	if *config != "" {
		if *orders {
			return errors.New("Выберите один режим подключения.")
		}
		raw, err := os.ReadFile(*config)
		b := Bench{}
		if err != nil || json.Unmarshal(raw, &b) != nil || !b.valid() {
			return errors.New("Проверьте профиль учебной кассы.")
		}
		app.Bench = &b
		app.Dir = filepath.Join(root, "TesseraKKT", "bench-"+b.Serial)
	}
	if err = os.MkdirAll(app.Dir, 0700); err != nil {
		return err
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer ln.Close()
	app.Origin = "http://" + ln.Addr().String()
	url := app.Origin + "/#" + app.Secret
	fmt.Println("Тессера Касса · Закройте это окно после работы.")
	if runtime.GOOS == "windows" {
		if !openURL(url) {
			fmt.Println(url)
		}
	} else {
		fmt.Println(url)
	}
	server := &http.Server{Handler: app, ReadTimeout: 10 * time.Second, WriteTimeout: 110 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	return server.Serve(ln)
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, strings.TrimSpace(err.Error()))
		os.Exit(1)
	}
}
