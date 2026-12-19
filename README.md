# dawgbets

An Australian horse racing value model, written in Go with only the standard library.

It looks for win bets where the model's chance for a horse is better than the
Betfair odds imply, and checks whether the edge is real before any money goes in.
See [PLAN.md](PLAN.md) for the full phased plan.

## Set up on your PC (one step)

**Windows:** open PowerShell and run these two commands. The first downloads the
setup script; the second runs it.

```powershell
Invoke-WebRequest https://raw.githubusercontent.com/Jortboy3000/dawgbets/main/scripts/setup-windows.ps1 -OutFile setup-windows.ps1
```

```powershell
powershell -ExecutionPolicy Bypass -File .\setup-windows.ps1
```

It installs Git and Go with winget if they're missing, puts the project in
`dawgbets` in your home folder, runs the tests, builds `dawg.exe`, downloads
Betfair's free price files, loads them and scores the market. Run it again any
time to update. Add `-Kash` to also download the Kash ratings, or
`-Dir D:\somewhere\dawgbets` to put it elsewhere.

**macOS or Linux:** install Git and Go 1.24 or newer, then:

```bash
curl -fsSLO https://raw.githubusercontent.com/Jortboy3000/dawgbets/main/scripts/setup-unix.sh
```

```bash
bash setup-unix.sh
```

## Try it

You need Go 1.24 or newer.

```bash
go run ./cmd/dawg demo
```

`demo` walks one made-up race through every step: scores, win chances,
blending with the market, the value check and the stake.

With real data, download Betfair's Australian and NZ thoroughbred price files
into `data/raw/` and load them (the setup scripts do this for you):

```bash
go run ./cmd/dawg fetch
go run ./cmd/dawg load
go run ./cmd/dawg baseline
go run ./cmd/dawg baseline -states NSW,VIC
```

`load` saves every race to `data/races.gob` and reports anything odd.
`baseline` scores the market itself: the bar any model has to beat.

`go run ./cmd/dawg ratings` tests Betfair's free Kash model ratings against the
market. Download the ratings into `data/kash/` first with
`go run ./cmd/dawg fetch -kash`.

`go run ./cmd/dawg train` builds each horse's form from its earlier runs in the
Betfair files, fits the form model and the blend with the market, tests them on
June 2025 to May 2026, and saves the model to `data/model.json`.

`go run ./cmd/dawg explain -date 2026-04-11 -track Randwick -race 7` shows one
race: each horse's price, BSP, result, and form, market and blend chances, then
what raised or lowered each horse's form chance. Run `train` first. It refuses
dates from June 2026 on, which stay unseen for the final test.

`go run ./cmd/dawg scope` counts the races in each group (NSW and VIC city and
country, the rest of Australia, NZ) and shows how much money is matched in
them, to size stakes to the market.

```bash
go test ./...
```

## Price movements before the jump (run on your PC)

Betfair blocks its historical data site from outside Australia, so this part
runs on your own computer.

1. Install Go 1.24 or newer from <https://go.dev/dl/>, and clone this repo.
2. Run the setup script above, or `go run ./cmd/dawg fetch` then
   `go run ./cmd/dawg load`.
3. Log in at <https://historicdata.betfair.com> with your Betfair account.
   Choose the free **Basic** plan, horse racing, Australia, win markets, and a
   month you also have in `data/raw/`. "Buy" it at $0 and download the
   `.tar` file into `data/stream/`. Start with one month: the files are large.
4. Run:

```bash
go run ./cmd/dawg moves
```

It writes `data/moves.csv`, with each horse's last traded price 60, 30, 10, 5
and 1 minutes before the scheduled start. Then it compares those prices with
BSP: how far they sit from BSP, and how well they predict winners.

## Layout

| Folder | What it does |
|---|---|
| `cmd/dawg/` | The `dawg` program and its commands |
| `internal/model/` | Scores, win chances, market chances, fitting weights, blending |
| `internal/stake/` | Value check, Kelly staking, commission |
| `internal/eval/` | Log-loss, beat-BSP check, profit with commission |
| `internal/betfair/` | Reads Betfair's monthly price files |
| `internal/form/` | Builds each horse's form from its earlier runs; rescales features |
| `internal/stream/` | Reads Betfair's historical stream files (.tar, .bz2) |
| `internal/ratings/` | Reads outside model ratings (Betfair's Kash model) |
| `internal/store/` | Groups runners into races; saves and loads them; the locked test period |
