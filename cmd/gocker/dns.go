package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"runtime"
	"strings"
)

// parseDNSAddrs splits a comma-separated GOCKER_DNS list (such as
// "1.1.1.1,8.8.8.8:53,[2606:4700:4700::1111]") into host:port entries.
func parseDNSAddrs(raw string) ([]string, error) {
	var addrs []string
	for _, part := range strings.Split(raw, ",") {
		s := strings.TrimSpace(part)
		if s == "" {
			continue
		}
		if ap, err := netip.ParseAddrPort(s); err == nil {
			addrs = append(addrs, ap.String())
			continue
		}
		if a, err := netip.ParseAddr(s); err == nil {
			addrs = append(addrs, net.JoinHostPort(a.String(), "53"))
			continue
		}
		return nil, errors.New("GOCKER_DNS: use IP addresses separated by commas, such as 1.1.1.1,8.8.8.8")
	}
	return addrs, nil
}

// customResolver returns a pure-Go resolver that tries each addr in order.
func customResolver(addrs []string) *net.Resolver {
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			var last error
			for _, addr := range addrs {
				conn, err := d.DialContext(ctx, network, addr)
				if err == nil {
					return conn, nil
				}
				last = err
			}
			return nil, last
		},
	}
}

// configureDNS applies GOCKER_DNS when set, and on Linux warns once when
// /etc/resolv.conf is missing (such as on stock Android) so outbound lookup
// failures are easy to diagnose.
func configureDNS() error {
	raw := strings.TrimSpace(os.Getenv("GOCKER_DNS"))
	if raw != "" {
		addrs, err := parseDNSAddrs(raw)
		if err != nil {
			return err
		}
		if len(addrs) > 0 {
			net.DefaultResolver = customResolver(addrs)
			slog.Info("using DNS servers from GOCKER_DNS", "servers", strings.Join(addrs, ","))
			return nil
		}
	}
	if runtime.GOOS == "linux" && !exists("/etc/resolv.conf") {
		slog.Warn("no /etc/resolv.conf found; DNS lookups may fail on [::1]:53. Set GOCKER_DNS=1.1.1.1,8.8.8.8 if this device has no system resolver")
	}
	return nil
}
