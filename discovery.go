package main

import (
	"context"
	"net"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"
)

func report(addr netip.Addr, name, details string) string {
	return "Связь есть. " + name + "\r\nIP-адрес кассы  " + addr.String() + "     Порт 12345\r\n" + details
}

// Only one attached LAN. Avoid selecting a network for the user when
// multiple adapters are active. Never cross the local /24 boundary.
func localRegisterNetwork() netip.Prefix {
	adapters, _ := net.Interfaces()
	var local netip.Prefix
	for _, a := range adapters {
		if a.Flags&(net.FlagUp|net.FlagBroadcast) != (net.FlagUp|net.FlagBroadcast) || a.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		n := strings.ToLower(a.Name)
		skip := false
		for _, tag := range []string{"virtual", "vethernet", "vpn", "wintun", "vmware", "vbox", "tap-", "tailscale", "zerotier", "docker", "bluetooth"} {
			if strings.Contains(n, tag) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		addresses, _ := a.Addrs()
		for _, x := range addresses {
			p, err := netip.ParsePrefix(x.String())
			if err != nil || !p.Addr().Is4() || !p.Addr().IsPrivate() || p.Bits() > 30 {
				continue
			}
			if p.Bits() < 24 {
				p = netip.PrefixFrom(p.Addr(), 24)
			}
			if local.IsValid() && local.Masked() != p.Masked() {
				return netip.Prefix{}
			}
			local = p
		}
	}
	return local
}

func smartPOS(name string) bool {
	stripped := strings.NewReplacer("-", "", " ", "", "_", "", "–", "").Replace(strings.ToUpper(name))
	return strings.Contains(stripped, "СМАРТПОС") || strings.Contains(stripped, "SMARTPOS")
}

func findRegisters(ctx context.Context, local netip.Prefix) string {
	if !local.IsValid() || !local.Addr().Is4() || !local.Addr().IsPrivate() || local.Bits() < 24 || local.Bits() > 30 {
		return "Не удалось выбрать одну локальную сеть.\r\nПроверьте подключение или введите IP-адрес кассы вручную."
	}
	source := net.TCPAddrFromAddrPort(netip.AddrPortFrom(local.Addr(), 0))
	d := net.Dialer{Timeout: 1400 * time.Millisecond, LocalAddr: source}
	var mu sync.Mutex
	var results []string
	var wg sync.WaitGroup
	slots := make(chan struct{}, 12)
	lan := local.Masked()
search:
	for addr := lan.Addr().Next(); lan.Contains(addr.Next()); addr = addr.Next() {
		if addr == local.Addr() {
			continue
		}
		select {
		case <-ctx.Done():
			break search
		case slots <- struct{}{}:
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			conn, err := d.DialContext(ctx, "tcp4", netip.AddrPortFrom(addr, 12345).String())
			if err != nil {
				return
			}
			defer conn.Close()
			stop := context.AfterFunc(ctx, func() { conn.Close() })
			defer stop()
			if conn.SetDeadline(time.Now().Add(10*time.Second)) != nil {
				return
			}
			name, details := identify(conn)
			if !smartPOS(name) {
				return
			}
			mu.Lock()
			results = append(results, report(addr, name, details))
			mu.Unlock()
		}()
	}
	wg.Wait()
	if len(results) == 0 {
		return "Касса не найдена.\r\nПроверьте питание и подключение к одной сети.\r\nПовторите поиск или укажите адрес кассы вручную."
	}
	sort.Strings(results)
	return strings.Join(results, "\r\n\r\n")
}

func discover() string {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	return findRegisters(ctx, localRegisterNetwork())
}
