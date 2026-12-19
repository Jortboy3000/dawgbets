package main

import (
	"fmt"

	"github.com/Jortboy3000/dawgbets/internal/form"
	"github.com/Jortboy3000/dawgbets/internal/pf"
	"github.com/Jortboy3000/dawgbets/internal/pfform"
	"github.com/Jortboy3000/dawgbets/internal/store"
)

// featureSet is the list of features a model uses, with their wording.
type featureSet struct {
	Names    []string
	Describe map[string]string
	YesNo    map[string][2]string
	// Groups of history features that are only placeholders when the horse
	// has no history; the key is the feature that says so.
	History map[string]map[string]bool
}

func (s featureSet) index(name string) int {
	for i, n := range s.Names {
		if n == name {
			return i
		}
	}
	return -1
}

// builtFeatures are the features of every race, plus which races have them
// for every runner.
type builtFeatures struct {
	set     featureSet
	feats   [][][]float64
	usable  []bool
	summary string
}

// buildFeatures works out the Betfair form features and, if pfDir isn't
// empty, adds the Punting Form features. A race is usable only when every
// runner has a Punting Form result, so the model never sees made-up zeros.
func buildFeatures(races []store.Race, pfDir string) (builtFeatures, error) {
	b := builtFeatures{
		set: featureSet{
			Names:    append([]string(nil), form.Names...),
			Describe: map[string]string{},
			YesNo:    map[string][2]string{},
			History:  map[string]map[string]bool{"first_start": form.HistoryFeatures},
		},
		feats:  form.Build(races),
		usable: make([]bool, len(races)),
	}
	for k, v := range form.Describe {
		b.set.Describe[k] = v
	}
	for k, v := range form.YesNo {
		b.set.YesNo[k] = v
	}
	for i := range b.usable {
		b.usable[i] = true
	}
	if pfDir == "" {
		return b, nil
	}

	saved, err := pf.LoadDir(pfDir)
	if err != nil {
		return b, err
	}
	if len(saved.Meetings) == 0 {
		return b, fmt.Errorf("no Punting Form results in %s: run dawg pf download first", pfDir)
	}
	res := pfform.Build(races, saved)
	b.set.Names = append(b.set.Names, pfform.Names...)
	for k, v := range pfform.Describe {
		b.set.Describe[k] = v
	}
	for k, v := range pfform.YesNo {
		b.set.YesNo[k] = v
	}
	b.set.History["pf_no_history"] = pfform.HistoryFeatures

	first, last := "", ""
	for _, m := range saved.Meetings {
		d := pf.Day(m.MeetingDate)
		if first == "" || d < first {
			first = d
		}
		if d > last {
			last = d
		}
	}
	inRange, kept := 0, 0
	for i, r := range races {
		for j := range b.feats[i] {
			row := res.Feats[i][j]
			if row == nil {
				row = make([]float64, len(pfform.Names))
			}
			b.feats[i][j] = append(b.feats[i][j], row...)
		}
		// Races outside the downloaded dates can't be used either.
		b.usable[i] = res.Matched[i] && r.Date >= first && r.Date <= last
		if r.Date >= first && r.Date <= last {
			inRange++
			if b.usable[i] {
				kept++
			}
		}
	}
	b.summary = fmt.Sprintf("Punting Form results %s to %s: %d of %d Betfair races in those dates have a result for every runner (%.1f%%)",
		first, last, kept, inRange, pct100(kept, inRange))
	return b, nil
}
