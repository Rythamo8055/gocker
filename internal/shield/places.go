package shield

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	settingPlaces = "shield.places"
	placeLasts    = 30 * 24 * time.Hour // addresses rarely move to another country
	placeRetry    = time.Hour
)

// place is the country in which an address was at some time, "" when the list knows none.
type place struct {
	Country string `json:"country"`
	At      int64  `json:"at"`
}

// places remembers the countries of the few machines of the panel, so that the list need not stay in memory for them.
type places struct {
	mu   sync.Mutex
	read bool
	all  map[string]place
	busy bool
	next time.Time // not before, after something went wrong
}

// Country tells in which country a machine of the panel is. An address nobody asked for before is looked up in the
// background; until then, and when nobody knows, the answer is "". The address itself is never sent anywhere: Gocker
// fetches the whole public list and looks into it here.
func (s *Service) Country(a netip.Addr) string {
	a = a.Unmap().WithZone("")
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return ""
	}
	p := &s.places
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.read {
		p.read = true
		if _, err := s.o.Store.Setting(context.Background(), settingPlaces, &p.all); err != nil || p.all == nil {
			p.all = map[string]place{}
		}
	}
	now := s.now()
	known, ok := p.all[a.String()]
	if (!ok || now.Sub(time.UnixMilli(known.At)) > placeLasts) && !p.busy && !now.Before(p.next) {
		p.busy = true
		go s.findPlace(a)
	}
	return known.Country
}

func (s *Service) findPlace(a netip.Addr) {
	ctx, cancel := context.WithTimeout(context.Background(), 11*time.Minute)
	defer cancel()
	code, err := s.placeOf(ctx, a)
	p := &s.places
	p.mu.Lock()
	defer p.mu.Unlock()
	p.busy = false
	if err != nil {
		p.next = s.now().Add(placeRetry)
		slog.Info("the country of a machine is not known", "err", err)
		return
	}
	p.all[a.String()] = place{code, s.now().UnixMilli()}
	for k, v := range p.all { // of machines that are gone
		if s.now().Sub(time.UnixMilli(v.At)) > 3*placeLasts {
			delete(p.all, k)
		}
	}
	if err := s.o.Store.SetSetting(ctx, settingPlaces, p.all); err != nil {
		slog.Warn("the country of a machine was not saved", "err", err)
	}
}

func (s *Service) placeOf(ctx context.Context, a netip.Addr) (string, error) {
	s.mu.Lock()
	g := s.geo
	s.mu.Unlock()
	if g != nil {
		return g.country(a), nil
	}
	name := filepath.Join(s.o.Dir, geoFiles[0])
	if a.Is6() {
		name = filepath.Join(s.o.Dir, geoFiles[1])
	}
	if i, err := os.Stat(name); errors.Is(err, fs.ErrNotExist) || err == nil && s.now().Sub(i.ModTime()) > placeLasts {
		if g, err := s.fetchGeo(ctx); err == nil {
			return g.country(a), nil
		} else if i == nil {
			return "", err
		}
	}
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	found := ""
	err = readRanges(f, func(first, last netip.Addr, code string) error { // line by line: the list takes no memory
		if first.Compare(a) <= 0 && a.Compare(last) <= 0 && len(code) == 2 && code != "ZZ" {
			found = code
		}
		return nil
	})
	return found, err
}
