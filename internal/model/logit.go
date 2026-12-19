package model

import "math"

// Race is one race prepared for fitting: a row of feature values for every
// runner, and which runner won.
type Race struct {
	Features [][]float64 // Features[runner][feature]
	Winner   int         // index of the winning runner
}

// Score is one horse's score: each feature value times its weight, added up.
func Score(weights, features []float64) float64 {
	s := 0.0
	for j, w := range weights {
		s += w * features[j]
	}
	return s
}

// RaceChances scores every runner in a race and turns the scores into win
// chances that add up to 1.
func RaceChances(weights []float64, race Race) []float64 {
	scores := make([]float64, len(race.Features))
	for i, f := range race.Features {
		scores[i] = Score(weights, f)
	}
	return WinChances(scores)
}

// FitOptions controls how weights are learned.
type FitOptions struct {
	Steps int     // most passes over all races; fitting stops early once settled
	Ridge float64 // pull towards zero to avoid overreacting to noise; 0 turns it off
}

// Fit learns one weight per feature so that, across all races, the chances
// given to the actual winners are as high as possible. This is the
// "conditional logit" model: horses only compete against the others in the
// same race.
//
// How it learns, in plain terms: on every pass it looks at each race and
// compares the winner's feature values with the field's chance-weighted
// average. Features where winners tend to sit above that average should get
// more weight; features where they sit below should get less.
//
// How far to move the weights each pass comes from Newton's method: it also
// measures how sharply the fit improves in each direction, so it takes big
// steps where the surface is flat and small ones where it is steep. It
// usually settles in under 10 passes. (Fixed-size steps either overshoot and
// bounce around, or crawl, when features overlap in what they measure.)
//
// Features should be on similar scales (for example, standardised to mean 0
// and spread 1).
func Fit(races []Race, nFeatures int, opt FitOptions) []float64 {
	return FitFrom(make([]float64, nFeatures), races, nFeatures, opt)
}

// FitFrom is Fit, starting from the given weights instead of zeros.
// The starting weights are not changed.
func FitFrom(start []float64, races []Race, nFeatures int, opt FitOptions) []float64 {
	w := append([]float64(nil), start...)
	n := float64(len(races))
	obj := func(w []float64) float64 {
		pen := 0.0
		for _, v := range w {
			pen += v * v
		}
		return LogLikelihood(w, races) - 0.5*opt.Ridge*pen
	}
	cur := obj(w)
	for step := 0; step < opt.Steps; step++ {
		// grad: which way to move. curve: how sharply the fit bends.
		grad := make([]float64, nFeatures)
		curve := make([][]float64, nFeatures)
		for j := range curve {
			curve[j] = make([]float64, nFeatures)
		}
		mean := make([]float64, nFeatures)
		for _, r := range races {
			chances := RaceChances(w, r)
			for j := range mean {
				mean[j] = 0
				for i, f := range r.Features {
					mean[j] += chances[i] * f[j]
				}
			}
			for j := 0; j < nFeatures; j++ {
				grad[j] += r.Features[r.Winner][j] - mean[j]
			}
			for i, f := range r.Features {
				p := chances[i]
				for j := 0; j < nFeatures; j++ {
					dj := f[j] - mean[j]
					for k := j; k < nFeatures; k++ {
						curve[j][k] += p * dj * (f[k] - mean[k])
					}
				}
			}
		}
		for j := 0; j < nFeatures; j++ {
			grad[j] = grad[j]/n - opt.Ridge*w[j]
			for k := j; k < nFeatures; k++ {
				curve[j][k] /= n
				curve[k][j] = curve[j][k]
			}
			curve[j][j] += opt.Ridge + 1e-9
		}
		d, ok := solve(curve, grad)
		if !ok {
			break
		}
		// Take the full step if it helps; otherwise try half, a quarter, ...
		improved := false
		for t := 1.0; t > 1e-4; t /= 2 {
			next := make([]float64, nFeatures)
			for j := range next {
				next[j] = w[j] + t*d[j]
			}
			if v := obj(next); v > cur {
				gain := v - cur
				w, cur, improved = next, v, true
				if gain < 1e-10 {
					return w
				}
				break
			}
		}
		if !improved {
			break
		}
	}
	return w
}

// solve finds x with a·x = b by Gaussian elimination. It returns false if a
// has no unique solution.
func solve(a [][]float64, b []float64) ([]float64, bool) {
	n := len(b)
	m := make([][]float64, n)
	for i := range m {
		m[i] = append(append([]float64(nil), a[i]...), b[i])
	}
	for col := 0; col < n; col++ {
		pivot := col
		for r := col + 1; r < n; r++ {
			if math.Abs(m[r][col]) > math.Abs(m[pivot][col]) {
				pivot = r
			}
		}
		if math.Abs(m[pivot][col]) < 1e-14 {
			return nil, false
		}
		m[col], m[pivot] = m[pivot], m[col]
		for r := 0; r < n; r++ {
			if r == col {
				continue
			}
			f := m[r][col] / m[col][col]
			for c := col; c <= n; c++ {
				m[r][c] -= f * m[col][c]
			}
		}
	}
	x := make([]float64, n)
	for i := range x {
		x[i] = m[i][n] / m[i][i]
	}
	return x, true
}

// LogLikelihood is the average natural log of the chance given to each
// race's winner. Closer to 0 is better. It is the negative of log-loss.
func LogLikelihood(weights []float64, races []Race) float64 {
	total := 0.0
	for _, r := range races {
		total += math.Log(RaceChances(weights, r)[r.Winner])
	}
	return total / float64(len(races))
}
