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
