package cases

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/dendrascience/dendra-code-library/lib/host"
)

// RowCase is one payload_transform test: an inbound row, and the row that
// should come out, or a reject. This is the only part of the test runner
// that is specific to the transform profile.
//
//	{"name": "drops the sentinel",
//	 "input": [{"name": "AirTC_Avg", "value": {"double": -7999}}],
//	 "want":  [{"name": "AirTC_Avg", "value": null}]}
//	{"name": "rejects an empty row", "input": [], "reject": true}
type RowCase struct {
	Name       string               `json:"name"`
	Input      host.Row             `json:"input"`
	Attributes map[string]AttrValue `json:"attributes,omitempty"`
	Time       int64                `json:"time,omitempty"`
	Want       host.Row             `json:"want,omitempty"`
	Reject     bool                 `json:"reject,omitempty"`
}

// ReadRows loads a transform's tests.json.
func ReadRows(path string) ([]RowCase, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cs []RowCase
	if err := json.Unmarshal(b, &cs); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return cs, nil
}

// RunRows runs payload_transform cases against a loaded module.
func RunRows(ctx context.Context, m *host.Module, cs []RowCase) (Report, error) {
	var logs []string
	tr, err := m.NewTransform(ctx, func(l string) { logs = append(logs, l) })
	if err != nil {
		return Report{}, err
	}
	defer tr.Close()
	var rep Report
	for _, c := range cs {
		// The deadline is checked before each call. A transform may also
		// be stopped mid-call, because that profile keeps cancellation on.
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		logs = nil
		res := Result{Name: c.Name}
		res.Pass, res.Detail = runRow(tr, c)
		res.Logs = logs
		rep.Results = append(rep.Results, res)
	}
	return rep, nil
}

func runRow(tr *host.Transform, c RowCase) (bool, string) {
	attrs, err := Attributes(c.Attributes)
	if err != nil {
		return false, err.Error()
	}
	if err := tr.Bind(attrs); err != nil {
		return false, err.Error()
	}
	got, keep, err := tr.Run(c.Input, c.Time)
	if err != nil {
		return false, err.Error()
	}
	switch {
	case c.Reject && !keep:
		return true, ""
	case c.Reject:
		return false, "want   the row rejected\ngot    " + rowText(got)
	case !keep:
		return false, "want   " + rowText(c.Want) + "\ngot    the row rejected"
	}
	if len(got) == len(c.Want) {
		same := true
		for i := range got {
			if got[i].Name != c.Want[i].Name || !got[i].Value.Equal(c.Want[i].Value, Tolerance(0, c.Want[i].Value)) {
				same = false
				break
			}
		}
		if same {
			return true, ""
		}
	}
	return false, "want   " + rowText(c.Want) + "\ngot    " + rowText(got)
}

func rowText(r host.Row) string {
	parts := make([]string, len(r))
	for i, f := range r {
		parts[i] = f.Name + "=" + f.Value.Text()
	}
	return "{" + strings.Join(parts, ", ") + "}"
}
