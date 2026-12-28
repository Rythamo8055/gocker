package runtime

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/boracomet/gocker/internal/core"
)

const labelComposeProject = "com.docker.compose.project"

// maxMeasured is how many containers of others are measured at a time. The rest is listed without figures.
const maxMeasured = 100

// Bystanders lists the containers of others on this engine and what they use now. It only reads.
func (d *Docker) Bystanders(ctx context.Context) ([]core.Bystander, error) {
	e, panel, err := d.connect(ctx)
	if err != nil {
		return nil, err
	}
	var found []struct {
		Id, Image, State, Status string
		Names                    []string
		Labels                   labels
		Ports                    []struct {
			IP                      string
			PrivatePort, PublicPort int
			Type                    string
		}
	}
	if err := e.call(ctx, http.MethodGet, "/containers/json", url.Values{"all": {"1"}}, nil, &found); err != nil {
		return nil, d.engineError(err)
	}
	out := []core.Bystander{}
	for _, f := range found {
		if f.Labels.ours(panel) || !containerID.MatchString(f.Id) || slices.ContainsFunc(f.Names, func(n string) bool { return strings.HasPrefix(n, "/"+adoptName(panel)) }) {
			continue
		}
		b := core.Bystander{ID: f.Id, Image: askedFor(f.Image), State: f.State, Status: f.Status, Ports: []string{}, CPU: -1,
			Group: cmp.Or(f.Labels[labelComposeProject], f.Labels[labelSwarmService])}
		if len(f.Names) > 0 {
			b.Name = strings.TrimPrefix(f.Names[0], "/")
		}
		for _, p := range f.Ports {
			if p.PublicPort == 0 {
				continue
			}
			at := strconv.Itoa(p.PublicPort) + "/" + p.Type
			if ip := strings.Trim(p.IP, "[]"); ip != "" && ip != "0.0.0.0" && ip != "::" {
				at = p.IP + ":" + at
			}
			if !slices.Contains(b.Ports, at) { // once for IPv4 and once for IPv6
				b.Ports = append(b.Ports, at)
			}
		}
		slices.Sort(b.Ports)
		out = append(out, b)
	}
	slices.SortFunc(out, func(a, b core.Bystander) int {
		return cmp.Or(strings.Compare(a.Group, b.Group), strings.Compare(a.Name, b.Name), strings.Compare(a.ID, b.ID))
	})
	d.measure(ctx, e, out)
	return out, nil
}

// measure fills in processor and memory of those that run. The use of the processor is the difference of two readings.
func (d *Docker) measure(ctx context.Context, e *engine, all []core.Bystander) {
	var run []int
	for i, b := range all {
		if b.State == "running" && len(run) < maxMeasured {
			run = append(run, i)
		}
	}
	if len(run) == 0 {
		return
	}
	read := func() []*statsReply {
		got := make([]*statsReply, len(run))
		each(len(run), func(k int) {
			if s, err := d.readStats(ctx, e, all[run[k]].ID); err == nil {
				got[k] = &s
			}
		})
		return got
	}
	first := read()
	select {
	case <-ctx.Done():
		return
	case <-time.After(d.sampleGap):
	}
	for k, s := range read() {
		if s == nil {
			continue
		}
		b := &all[run[k]]
		b.MemoryBytes = s.memory()
		if was := first[k]; was != nil {
			b.CPU = cpuPercent(was.CPUStats.CPUUsage.Total, s.CPUStats.CPUUsage.Total, s.Read.Sub(was.Read))
		}
	}
}
