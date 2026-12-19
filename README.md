# dawgbets

An Australian horse racing value model, written in Go with only the standard library.

It looks for win bets where the model's chance for a horse is better than the
Betfair odds imply, and checks whether the edge is real before any money goes in.
See [PLAN.md](PLAN.md) for the full phased plan.

## Try it

You need Go 1.24 or newer.

```bash
go run ./cmd/dawg demo
```

`demo` walks one made-up race through every step: scores, win chances,
blending with the market, the value check and the stake.

With real data: download the Australian and NZ thoroughbred files from
<https://betfair-datascientists.github.io/data/dataListing/> into `data/raw/`
(the yearly .zip files and monthly .csv files both work), then:

```bash
go run ./cmd/dawg load
go run ./cmd/dawg baseline
go run ./cmd/dawg baseline -states NSW,VIC
```

`load` saves every race to `data/races.gob` and reports anything odd.
`baseline` scores the market itself: the bar any model has to beat.

`go run ./cmd/dawg ratings` tests Betfair's free Kash model ratings against the
market. Download the `Kash_Model_Results_*.csv` files from the same data page
into `data/kash/` first.

`go run ./cmd/dawg train` builds each horse's form from its earlier runs in the
Betfair files, fits the form model and the blend with the market, tests them on
June 2025 to May 2026, and saves the model to `data/model.json`.

```bash
go test ./...
```

## Layout

| Folder | What it does |
|---|---|
| `cmd/dawg/` | The `dawg` program and its commands |
| `internal/model/` | Scores, win chances, market chances, fitting weights, blending |
| `internal/stake/` | Value check, Kelly staking, commission |
| `internal/eval/` | Log-loss, beat-BSP check, profit with commission |
| `internal/betfair/` | Reads Betfair's monthly price files |
| `internal/form/` | Builds each horse's form from its earlier runs; rescales features |
| `internal/ratings/` | Reads outside model ratings (Betfair's Kash model) |
| `internal/store/` | Groups runners into races; saves and loads them; the locked test period |
