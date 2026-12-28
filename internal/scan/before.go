package scan

import (
	"context"
	"errors"
	"strconv"

	"github.com/boracomet/gocker/internal/core"
)

var errNoAnswer = errors.New("osv.dev did not answer about every package")

// Urgent looks at a version that is not live yet and returns the most serious findings that nobody chose to ignore.
// The packages are only compared when that is switched on. After an error the list holds what was found all the same.
// Nothing is saved: the scan of what is live does that.
func (s *Service) Urgent(ctx context.Context, app core.App, v core.NewVersion) ([]core.Text, error) {
	ctx, stop := context.WithTimeout(ctx, s.tm.before)
	defer stop()
	set, err := s.settings(ctx)
	if err != nil {
		return nil, err
	}
	ignored, err := s.ignoredKeys(ctx, app.ID)
	if err != nil {
		return nil, err
	}
	var list []Finding
	var pkgs, inside []pkg
	var images []Image
	var failed error
	if v.Dir != "" {
		r, err := s.scanCode(ctx, app, v.Dir)
		if err != nil {
			return nil, err
		}
		list, pkgs = r.Findings, r.pkgs
	}
	for _, one := range v.Images {
		im, found, err := s.openImage(ctx, app, one, len(v.Images) == 1, v.Open)
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		images, inside = append(images, im), append(inside, found...)
	}
	if all := append(append([]pkg{}, pkgs...), inside...); set.Online && len(all) > 0 {
		a, err := s.osv.lookup(ctx, all)
		if err == nil && a.missed > 0 {
			err = errNoAnswer
		}
		failed = errors.Join(failed, err)
		list = append(append(list, a.findings(pkgs)...), a.imageFindings(images, inside, originOf(app))...)
	}
	var out []core.Text
	for _, f := range list {
		if f.Severity != Critical || ignored[f.Key] {
			continue
		}
		where, text := f.File, f.Title
		if f.Line > 0 {
			where += ":" + strconv.Itoa(f.Line)
		}
		switch {
		case f.Kind == KindSecret:
			text = core.Tf("%s (%s), which has to be renewed, because whoever has the code has it too", "%s (%s); yenilenmesi gerekir, çünkü kodu gören herkes onu da gördü", text, where)
		case where != "":
			text = core.Tf("%s (%s)", "%s (%s)", text, where)
		}
		out = append(out, text)
	}
	return out, failed
}
