package main

// The tuner: which detection settings detect best on the clip pack replayed
// as this PC and setup (pack.go). It starts from Swatch custom's settings,
// and only ever tries values these settings have shipped with or were
// tested at on the clips. The failures on the pack say which settings are
// worth trying (a false fire while turning: max_turn, ...); every candidate
// is scored on the whole pack (false fires first, then misses, then
// starts), never on one clip, so a change that fixes one clip and breaks
// another loses. At most tuneMaxEvals whole-pack replays: about 45 minutes
// on a normal PC.

import "sort"

// tuneParam is one setting the tuner may change, and the values it may try.
type tuneParam struct {
	key    string
	values []int
	get    func(*Settings) *int
}

var tuneParams = []tuneParam{
	{"max_turn", []int{24, 28, 32}, func(s *Settings) *int { return &s.MaxTurn }},
	{"min_cloud_share", []int{50, 55, 60}, func(s *Settings) *int { return &s.MinCloudShare }},
	{"confirm_ms", []int{25, 34}, func(s *Settings) *int { return &s.ConfirmMs }},
	{"min_specks", []int{14, 16}, func(s *Settings) *int { return &s.MinSpecks }},
	{"min_thickness", []int{16, 20, 25}, func(s *Settings) *int { return &s.MinThickness }},
	{"speck_contrast", []int{22, 24, 26}, func(s *Settings) *int { return &s.SpeckContrast }},
}

// symptomParams: which settings a kind of failure points to.
var symptomParams = map[string][]string{
	"false": {"max_turn", "min_cloud_share", "confirm_ms", "min_thickness"},
	"miss":  {"confirm_ms", "min_specks", "max_turn", "min_cloud_share"},
	"start": {"speck_contrast", "min_thickness"},
}

// tuneMaxEvals: the most whole-pack replays one tuning does.
const tuneMaxEvals = 16

// TuneProgress is shown while tuning.
type TuneProgress struct {
	Eval, MaxEvals int // whole-pack replays done, at most
	Best           PackEval
	Trying         string // what's being tried now
}

// TuneResult is what tuning found.
type TuneResult struct {
	Best  Settings
	Eval  PackEval
	Base  PackEval // the starting settings' score
	Evals int
	Tried []string // "max_turn 24: 0 false, 1 miss, 2 starts" ...
}

func tuneParamByKey(k string) *tuneParam {
	for i := range tuneParams {
		if tuneParams[i].key == k {
			return &tuneParams[i]
		}
	}
	return nil
}

// tuneSearch finds the best settings from base, scoring each candidate with
// eval (the whole pack). Deterministic: the same scores give the same result.
func tuneSearch(base Settings, eval func(Settings) PackEval, progress func(TuneProgress)) TuneResult {
	res := TuneResult{Best: base}
	score := func(s Settings, label string) PackEval {
		if progress != nil {
			progress(TuneProgress{Eval: res.Evals, MaxEvals: tuneMaxEvals, Best: res.Eval, Trying: label})
		}
		e := eval(s)
		res.Evals++
		res.Tried = append(res.Tried, label+": "+evalSummary(e))
		return e
	}
	res.Eval = score(base, "starting settings")
	res.Base = res.Eval
	if res.Eval.Done() {
		return res
	}
	// round 1: one setting at a time, the ones the failures point to
	var keys []string
	seen := map[string]bool{}
	add := func(sym string) {
		for _, k := range symptomParams[sym] {
			if !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
	}
	if res.Eval.FalseFires > 0 {
		add("false")
	}
	if res.Eval.Misses > 0 {
		add("miss")
	}
	if res.Eval.BadStarts > 0 {
		add("start")
	}
	type win struct {
		key string
		val int
		e   PackEval
	}
	var wins []win
	for _, k := range keys {
		p := tuneParamByKey(k)
		for _, v := range p.values {
			if v == *p.get(&base) || res.Evals >= tuneMaxEvals-2 {
				continue
			}
			s := base
			*p.get(&s) = v
			e := score(s, fmtf("%s %d", k, v))
			if e.better(res.Base) {
				wins = append(wins, win{k, v, e})
			}
			if e.better(res.Eval) {
				res.Best, res.Eval = s, e
			}
			if res.Eval.Done() {
				return res
			}
		}
	}
	// round 2: the best value of each setting that helped, put together
	// (best first, adding one setting at a time while it keeps helping)
	sort.SliceStable(wins, func(i, j int) bool { return wins[i].e.better(wins[j].e) })
	used := map[string]bool{}
	cur := res.Best
	curE := res.Eval
	for _, w := range wins {
		if used[w.key] || res.Evals >= tuneMaxEvals {
			continue
		}
		used[w.key] = true
		p := tuneParamByKey(w.key)
		if *p.get(&cur) == w.val {
			continue
		}
		s := cur
		*p.get(&s) = w.val
		e := score(s, fmtf("+ %s %d", w.key, w.val))
		if e.better(curE) {
			cur, curE = s, e
		}
		if curE.Done() {
			break
		}
	}
	if curE.better(res.Eval) {
		res.Best, res.Eval = cur, curE
	}
	return res
}

// evalSummary is one line about a pack score.
func evalSummary(e PackEval) string {
	return fmtf("%d false detection%s, %d miss%s, %d start%s off", e.FalseFires, plural(e.FalseFires), e.Misses, pluralEs(e.Misses), e.BadStarts, plural(e.BadStarts))
}

func pluralEs(n int) string {
	if n == 1 {
		return ""
	}
	return "es"
}
