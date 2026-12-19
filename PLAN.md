# dawgbets: Australian horse racing value model

**Status:** Phases 0 to 3 done. Phase 5 tried with free Betfair-only data: no edge, as expected. Next step needs richer form data; see Progress near the end.
**Language:** Go, using only its standard library (no outside packages).
**Goal:** find win bets where the model's chance for a horse is better than the Betfair odds imply, and prove the edge is real before staking real money.

---

## How it works (the whole system in five steps)

1. **Score** each horse from its form (speed, class, barrier, track rating and so on).
2. **Turn the scores in a race into win chances** that add up to 100%.
3. **Blend** those chances with the chances implied by the Betfair odds.
4. If *our chance × the odds* is comfortably above 1, it's a **value bet**. Stake a small, fixed share of the bankroll.
5. **Check** afterwards whether the price we took beat the Betfair Starting Price (BSP).

Steps 1 to 3 are the published approach professional syndicates use. The edge comes from good features, clean data and getting good prices, not from a fancier formula.

## Ground rules

- **Measure before adding.** A new factor or a more complex model stays only if it beats the current version on races the model has never seen.
- **Lock away a final test period.** The most recent 6 months of data are not touched until the Phase 6 go/stop check.
- **Judge by beating BSP, not by short-term profit.** Profit over a few hundred bets is mostly luck.
- **Every phase has a time limit.** If a phase runs over, stop and decide whether it's worth more time.
- **You should be able to follow every step.** Each step gets a plain-English explainer before it's built, and an `explain` command shows the numbers for any race.

## Scope

- **Bet on:** win markets, NSW and VIC city thoroughbred meetings.
- **Train on:** all Australian thoroughbred races.
- **Betting account:** Betfair Australia (account made, awaiting approval). Sportsbet is not used for the model.

## Data sources

| Source | What it gives | Cost | When |
|---|---|---|---|
| Betfair monthly price files | Odds, BSP, matched volumes, AU/NZ from Jan 2020 (confirmed) | Free | Phase 1 |
| Punting Form | Form, barrier, jockey, weight, margins, track condition; sectional times from Professional up | Starter $59 a month (includes the API); Professional $297; Modeller (historical point-in-time data) by quote | Phase 4 |
| Betfair API runner details | Barrier, jockey, trainer, weight and recent form for runners in upcoming races (to check on day one) | Free with the Betfair account | Phase 4, logged from now on |
| Racing Australia | Fields, results, scratchings, gear, barrier trials, basic breeding | Free, but check the terms on scraping | Later |
| Racing NSW / Racing Victoria | Stewards' reports, track ratings, rail positions | Free | Later |
| Bureau of Meteorology | Rainfall | Free | Later |

### Free data: what we have, what's worth getting, and what to skip (checked December 2026)

**Already have, or built and waiting for your PC**

| Source | What it gives | Status |
|---|---|---|
| Betfair monthly price files | Prices, BSP, matched money, results, AU/NZ from 2020 | Loaded and tested: the market is very hard to beat with it |
| Betfair Kash ratings | A public model's rated price for every runner | Tested: adds nothing |
| Betfair Top 5 model and Hub tipster results | Ranks of each race's top 5 horses since 2019; experts' tips since May 2024 | Tested: add nothing, and backing them loses at BSP |
| Betfair historical stream, Basic tier | Last traded price every minute before the jump | Reader built (`dawg moves`); download on your PC |
| Betfair API runner details | Barrier, jockey, trainer, weight, form, sire, dam for upcoming races | Logger built (`dawg collect`); runs on your PC from approval day. Builds history only going forward |

**Free and worth trying next**

| Source | What it gives | Effort |
|---|---|---|
| Open-Meteo weather archive | Hourly rain, wind and temperature for any place, back decades. Free for non-commercial use, no key | Small, but its host isn't on this cloud environment's allow list: either add it, or run on your PC. Weather mostly acts through track condition, so expect little |
| Racing Queensland open data web service | Queensland race fields with jockey, trainer and weight, track rating, class, gear changes and stewards' summaries | Medium. Queensland only, and its documentation shows no finishing positions or margins, so it can't replace form history |
| Punting Form free plan | Form guide and speed maps on the website, Saturday city ratings | Reading only, no API. Fine for checking races by hand |

**Free, but not usable for building a database**
- **Racing Australia, Racing.com, Racing NSW:** full form and results, free to read. Their terms forbid copying or reproducing it, and Racing.com's terms specifically ban scraping and building a database. We won't scrape them.
- **Kaggle "Horse Racing Market Prediction":** about 60 MB of Australian runners with barrier, weight, margins and tips. It's a one-off collection from a few years ago, never updated, and licensed for non-commercial use only. Too small and old to train on alongside our data.

**Paid, for comparison**
- Punting Form Starter $59 a month (API), Professional $297 (sectional times), Modeller by quote (point-in-time history).
- SmartPunters historical bookmaker odds: from A$0.20 a day per bookmaker (results and opening/closing odds) to $1.20 (every price move).
- The Racing API (UK-based) lists an Australian add-on, but it's marked "currently unavailable".

**Bottom line:** no free source gives NSW/VIC form history (margins, barriers, class, track condition) that we're allowed to store. Betfair's free ratings and tips are all tested and add nothing. The free path left is: collect runner details from the Betfair API going forward, and add weather cheaply. For the form history itself, the realistic route is still one paid month of Punting Form.

**Confirmed in Phase 0:** plain CSV files from `betfair-datascientists.github.io/data/dataListing/`, one row per runner. They have BSP, matched prices before and during the race, and the best back and lay prices at the scheduled start. They do **not** have prices at set times before the jump (say 30 or 10 minutes out); for that, Betfair sells historical stream data at `historicdata.betfair.com`.

## Code layout (proposed)

One program, `dawg`, with a command for each job:

```
dawgbets/
  cmd/dawg/          the program and its commands
  internal/betfair/  read Betfair price files; later, the live API
  internal/form/     read Punting Form data; match horses to Betfair runners
  internal/store/    our own compact race and runner files on disk
  internal/model/    features, scores, win chances, blend
  internal/eval/     log-loss, beat-BSP check, profit simulation
  internal/stake/    bet sizing
  internal/live/     paper-trading feed and local web page
  docs/              plain-English explainers, one per step
```

Commands: `dawg load`, `dawg train`, `dawg backtest`, `dawg explain <race>`, `dawg live`.

---

## Phases

Time limits are first guesses, based on part-time evening work. We'll adjust them as we go.

### Phase 0: Setup and data check
- **Goal:** have the tools and know exactly what the data contains.
- **Must have:** Go installed on your PC; one month of Betfair price files downloaded and inspected; the file format and fields written down.
- **Nice to have:** a sample of Punting Form data to check how its races and horse names line up with Betfair's.
- **Would be cool:** a short note on how many NSW/VIC city races a month we'd be betting on.
- **Future:** Betfair API keys, which are needed from Phase 7.
- **Time limit:** 1 week.
- **Go/stop check:** the files have the prices we need (BSP plus prices before the jump). If they don't, find another price source before going further.

### Phase 1: Load the price data
- **Goal:** turn the Betfair monthly files into our own clean race and runner store.
- **Must have:** `dawg load` reads every month from Jan 2020; handles scratchings and dead heats; prints counts of races and runners per month.
- **Nice to have:** a quick report of races with missing or strange prices.
- **Would be cool:** loading the full history in under a minute.
- **Future:** loading new months automatically.
- **Time limit:** 1 to 2 weeks.
- **Go/stop check:** spot-check 3 races against Betfair's website; each race's implied chances add up to a little over 100%.

### Phase 2: Testing tools
- **Goal:** a fair, repeatable way to score any model, built before any model.
- **Must have:** split races by date into training and test periods; log-loss (how well the chances predicted winners); beat-BSP check; simulated profit with Betfair commission included.
- **Nice to have:** results broken down by state, track, distance and price range.
- **Would be cool:** a simple HTML report with charts, made with Go's standard library.
- **Future:** automatic comparison between model versions.
- **Time limit:** 1 week.
- **Go/stop check:** the tools give the same answer twice on the same data, and their numbers match a hand calculation on a few races.

### Phase 3: Market-only baseline
- **Goal:** prove the tools work, using a "model" that just copies the market.
- **Must have:** win chances from Betfair odds with the bookmaker margin removed; scored with the Phase 2 tools.
- **Nice to have:** a comparison of how accurate early prices are against BSP.
- **Would be cool:** a look at the favourite-longshot bias, where long shots tend to be overbet.
- **Future:** none.
- **Time limit:** 3 days.
- **Go/stop check:** the baseline scores about the same as the market. If it doesn't, the tools have a bug.

### Phase 4: Form data
See "Next data: the plan" below for the steps, costs and checks.
- **Goal:** get the information the market might underuse (barrier, jockey and trainer, weight, track condition, beaten margins, run style), and link every past run to its Betfair runner.
- **Must have:** history from 2021 for every Australian race, loaded and matched to Betfair runners by date, track, race number and name; a report of unmatched runners.
- **Nice to have:** a free daily log of Betfair's own runner details for city races, from the Betfair API.
- **Would be cool:** match rate above 99%.
- **Future:** sectional times (Punting Form Professional or Modeller); stewards' reports, rail positions, rainfall.
- **Time limit:** 2 weeks, and one paid month at most before the go/stop check.
- **Go/stop check:** at least 97% of runners matched, and the rest checked by hand.

### Phase 5: Form model, first version
- **Goal:** a simple, explainable model that rates horses from form alone.
- **Must have:** 10 to 15 strong features (e.g. recent speed, class change, barrier, weight, track rating, days since last run, jockey and trainer form); fitted on training races; `dawg explain <race>` shows each horse's score breakdown.
- **Nice to have:** a plain-English write-up of what the model learned (which factors matter most).
- **Would be cool:** features from sectional times.
- **Future:** breeding for first starters and wet tracks; boosted decision trees.
- **Time limit:** 2 to 3 weeks.
- **Go/stop check:** on test races, the model clearly beats "every horse has equal chances", and its top-rated horses win more often than its lower-rated ones.

### Phase 6: Blend, staking and the big check
- **Goal:** combine the model with the market, size the bets, and decide whether there's a real edge.
- **Must have:** blend weights fitted on training data; value-bet rule; fractional Kelly staking; full backtest with commission; **one run on the locked final test period.**
- **Nice to have:** results by price range, track and time before the jump.
- **Would be cool:** a check of how sensitive results are to the blend and staking settings.
- **Future:** place markets.
- **Time limit:** 2 weeks.
- **Go/stop check (the most important one):** on the locked final period, the blend predicts winners better than the market alone, *and* simulated bets at prices before the jump beat BSP on average over at least 1,000 bets after commission.
  **If not, stop. No real money.** Go back to Phase 5 features, or end the project.

### Phase 7: Live feed and paper trading
- **Goal:** run the model on real upcoming races without risking money.
- **Must have:** Betfair API connection; a local web page showing upcoming races, live odds, model chances, value flags and suggested stakes; every suggested bet logged and checked against BSP automatically.
- **Nice to have:** alerts when a value bet appears.
- **Would be cool:** a running chart of beat-BSP results.
- **Future:** live updates from Betfair's streaming feed instead of checking every few seconds.
- **Time limit:** 2 weeks to build, then **at least 4 to 8 weeks or 500 bets** of paper trading.
- **Go/stop check:** paper bets beat BSP on average, in line with the backtest.

### Phase 8: Real bets, with you confirming each one
- **Goal:** small real stakes, one click to confirm each bet.
- **Must have:** a fixed bankroll you can afford to lose; stop rules (for example, pause after a set drawdown); a log of every bet.
- **Nice to have:** a monthly report.
- **Would be cool:** none yet.
- **Future:** fully automatic betting, only after a long record of beating BSP.
- **Time limit:** ongoing, reviewed monthly.
- **Go/stop check:** keep beating BSP. If the edge fades for 2 months, drop back to paper trading.

---

## What not to spend time on yet

- GPU, neural networks or boosted trees (until Phase 5 shows the simple model has value)
- Automated bet placing (until Phase 8)
- Dozens of features (until the first 10 to 15 work)
- Dashboards and UI (until Phase 7)
- Making the code faster (until something is actually slow)

## Glossary

- **Implied chance:** 1 ÷ decimal odds. Odds of 4.0 imply a 25% chance.
- **Overround:** the amount by which a race's implied chances add up to more than 100%. It's the market's built-in margin.
- **BSP (Betfair Starting Price):** the final price at the jump. It's the best single guess of a horse's true chance.
- **Beating BSP:** taking a price before the jump that's longer than the final BSP. Doing this consistently is the strongest early sign of an edge.
- **Log-loss:** a score for how good a set of win chances was. Lower is better.
- **Feature:** one input to the model, such as barrier or days since the last run.
- **Blend:** combining the model's chances with the market's chances.
- **Kelly staking:** sizing each bet by how big the edge is. "Fractional" Kelly bets a share of that, to cut the swings.
- **Commission:** Betfair's cut of net winnings on each market.
- **Backtest:** replaying past races to see how the model would have done.
- **Locked test period:** recent data kept unseen until the final check, so the result can't be fooled by tuning.

## Next data: the plan

**Why:** two tests showed that anything built from Betfair's own files is already in the price. The form model learned real things (log-loss 2.04 against 2.23 for equal chances) but added nothing to the market. To find an edge we need information that isn't in those files.

**What to get, best first.** Each item is in Punting Form's form data. None of it is secret, so the market already knows it. The hope is that the market weighs some of it badly.
1. **Beaten margins:** how far behind the winner a horse finished. "Lost by a nose" and "lost by 10 lengths" both count as unplaced in our data now.
2. **Barrier,** with track and distance (wide barriers hurt more on tight tracks and at short trips).
3. **Weight,** and the change from the horse's last start.
4. **Track condition** (Good, Soft, Heavy), and how the horse has done on each.
5. **Class:** the race grade or rating band, and whether it is going up or down.
6. **Jockey and trainer** results over the last year, and jockey changes.
7. **Run style and pace:** where the horse settles (leader, midfield, back), and how many leaders a race has. Speed maps are built from this.
8. **Gear changes** (blinkers on, etc.) and first-up or second-up records.

**Where to get it, cheapest first.**

| Step | What | Cost | When |
|---|---|---|---|
| A | Betfair API runner details: barrier, jockey, trainer, weight and form for upcoming races. A small `dawg collect` command saves them each day for NSW/VIC city races, with prices at 60, 30, 10, 5 and 1 minutes out | Free | As soon as the Betfair account is approved, on your PC |
| B | Punting Form Starter for one month. Check that the API returns past meetings back to 2021 with each runner's past runs, then download them all and cancel | $59, once | After step A works |
| C | Punting Form Modeller (point-in-time data, sectional times) | By quote | Only if step B's test shows an edge |

Step A alone is too slow: about 1,700 city races a year, so it would take years to have enough history to fit a model on. Its value is that it costs nothing, gives live data for paper trading (Phase 7), and checks step B's data against what Betfair shows.

**Step B in detail.**
- **Goal:** in one paid month, find out whether better form information beats the market at BSP.
- **Must have (first 2 days):** confirm that the API returns past meetings, not just upcoming ones, and how far back. Read the terms: personal use only, and no sharing of the data. If past meetings aren't available, cancel straight away.
- **Must have (week 1):** a `dawg pf` command that downloads every Australian meeting from 2021, saves the raw replies in `data/pf/` (never committed), and can resume where it stopped. Then match each runner to Betfair by date, track, race number and name.
- **Must have (weeks 2 to 3):** add items 1 to 6 above as features, using only runs before each race, and re-run `dawg train` with the same test as before.
- **Nice to have:** run style and pace (item 7).
- **Would be cool:** `dawg explain` shows the new features in plain words.
- **Future:** sectional times, if step C goes ahead.
- **Time limit:** the one paid month. The raw data stays on your PC after cancelling (check the terms allow this).
- **Go/stop check:** on NSW/VIC test races, the blend gives form a weight clearly above zero and beats the market's log-loss. Then betting at BSP returns better than −3% (about the cost of commission) on at least 500 bets. If not, stop: the same public information is unlikely to beat the market in a different form.

**What Punting Form's public API docs say (read December 2026, docs.puntingform.com.au):**
- **Starter ($59) includes the API:** meetings list, fields, form, results, jockey and trainer strike rates, Punting Form's ratings, scratchings and track conditions, each as JSON or CSV. Sectional times and benchmarks need Modeller.
- **Results, per meeting (`/v2/form/results?meetingId=…&raceNumber=0`):** for every runner, finishing position, margin, barrier (and the original barrier before scratchings), weight, jockey claim, jockey, trainer, in-run positions (e.g. 2-2-1), official starting price and price moves, gear changes and stewards' notes. Per race: track condition, race time, last 600 m time, wind speed and direction, weight type, and (added recently) distance and class. That covers items 1 to 6 and most of 7 and 8 in the list above.
- **Form, per meeting:** each runner's last 10 runs with all of the above, plus Betfair SP, prize money, rail position and runs since a spell.
- **Meetings list (`/v2/form/meetingslist?meetingDate=YYYY-MM-DD`):** gives the meeting ids needed for the other calls. The docs call it "upcoming meetings for a given day" and **don't say whether past dates work, or how far back.** That's still the first check, and it can only be done with a key.
- **A trap to avoid:** the form reply also has career totals and jockey/trainer strike rates. Those are probably as they stand on the day you download them, not as they stood before an old race (Modeller sells "point-in-time" data separately, which suggests this). Using them for old races would leak the future. So we'd download **results for every meeting** and work out every feature ourselves from earlier runs, as the current form builder does.
- **Size:** about 2,000 race days since 2021, so about 2,000 meetings-list calls plus one results call per meeting (roughly 15,000). Fine within a month, at a polite pace. The docs don't state a rate limit.
- **Revised step B:** on day one, ask the meetings list for a date in 2021. If it returns meetings with results, download everything. If it only returns upcoming meetings, cancel: the form reply's 10 runs per horse can't rebuild old races cleanly.

**Weather and other outside factors:** test these later, and only after step B. Weather mostly reaches the result through the track condition, which step B already covers. Breeding (for first starters and wet tracks) and climate are "Future".

**What could go wrong.**
- **Punting Form's free plan has no API.** Starter's API may only cover upcoming meetings, which is why the first check is in the first 2 days.
- **Past-run data can quietly include the future.** For example, a horse's career record as it stands today, not as it stood before an old race. Every feature must be worked out from runs dated before the race, as the current form builder does.
- **Name matching:** Punting Form and Betfair may spell names differently (apostrophes, "(NZ)" suffixes). The unmatched report will show this.
- **Honest odds:** professional syndicates already use this data. The most likely result is a small improvement or none. The check above keeps the cost to one month.

## Progress

### Done (in the cloud)
- **Phase 0:** Go project set up. Betfair files located, downloaded (Jan 2020 to Nov 2026, 120 MB) and inspected.
- **Phase 1:** `dawg load` reads all 83 months into `data/races.gob` in about 12 seconds: **134,413 races, 1.32 million runners.** Two file quirks handled: a byte-order mark at the start of the 2023 files, and April 2025 using D/MM/YYYY dates and 12-hour times. 459 dead heats, 393 runners with no BSP, and about 2% of races whose BSP chances add up outside 95 to 110% (to look into).
- **Phase 2:** testing tools built and checked by hand calculations in tests: log-loss, beat-BSP, profit with commission; plus win chances, weight fitting, blending and Kelly staking.
- **Phase 3:** `dawg baseline` scores the market on everything before the locked period (124,308 races).

### What Phase 3 showed
- **BSP is very hard to beat.** Its log-loss is 1.799, against 2.249 for "every horse equal". A model must get below 1.799 to add anything.
- **There's no free favourite-longshot bias.** Once the market margin is removed, BSP chances match how often horses actually win to within about 0.2 percentage points at every price range. No simple "back favourites" or "lay long shots" edge exists here.
- **The best back price at the scheduled start was on average 2.1% shorter than BSP,** and longer than BSP only 37% of the time. Taking the price at the scheduled start is usually worse than taking BSP. In live betting, that makes "take BSP" a strong default, with an early price taken only when it's clearly better.
- NSW and VIC alone look the same (log-loss 1.786 on 57,380 races).

### Betfair's free Kash ratings (tested as a free check before paying for form data)
`dawg ratings` blends the Kash ratings with the market, fitting on races before June 2025 and testing on 18,335 races from June 2025 to May 2026.
- **Kash adds nothing the market doesn't already know.** The fitted blend puts a weight of 0.02 on Kash and 1.0 on the market, and its log-loss equals the market's (1.7902). The ratings are public, so the market has already priced them in.
- **A betting result that looks good but shouldn't be trusted:** betting where the blend saw value at the scheduled-start price returned +20% on 1,694 bets, but with a standard error of ±13%, so it could easily be luck. The same bets taken at BSP lost 7.8%. Those prices were 33% longer than BSP on average and longer 91% of the time, against 2% shorter for runners in general. So the test mostly picked thin markets where the price shown at the scheduled start probably couldn't really be taken in any size. The files don't say how much money was available at those prices.
- **Lesson for the backtests:** a value test is only as good as the price we assume we could take. Results at BSP are the honest benchmark until we have prices with the amounts available.

### Betfair Hub's Top 5 model and tipsters (`dawg signals`, tested December 2026)
Same method as the Kash test: fit on races before June 2025, test on June 2025 to May 2026, locked period left out.
- **Top 5 model (ranks its top 5 horses in about 131,000 races since 2019): adds nothing.** Adding its ranks to the scheduled-start market changes log-loss by 0.0001 (1.7719 to 1.7718, 16,297 test races). Every rank's weight is near zero, and slightly negative. Backing every rank-1 horse at BSP returned −7.6% (±1.8%), and ranks 2 to 5 did the same or worse. NSW/VIC only: the same.
- **Hub tipsters (8,670 Australian thoroughbred back-to-win tips since May 2024): add nothing, and lose.** Adding tips makes log-loss slightly worse (1.8069 to 1.8073). Backing every tipped horse at BSP returned −12.0% (±3.4%) on the test races, and best bets −8.9% (±5.6%). Of the 15 tipsters with 100 or more tips, none is clearly ahead: the best is +2.6% (±9.9%), and several lose 20% or more. Tipped horses lose a little more than average, which suggests published tips push prices shorter.
- **The thin-market trap again:** betting the blend's "value" looked like +22% at scheduled-start prices (Top 5), but −7% at BSP. The prices were 34% longer than BSP on average.
- **Conclusion:** none of Betfair's free ratings or tips beat the market: Kash, Top 5 or tipsters. That closes the free-ratings path.

### Form built from the Betfair files (Phase 5, free-data version)
`dawg train` builds 16 form features for every runner from its earlier runs in the Betfair files (days since last run, past market chances, placings, how short it traded in-running, distance change, track history, saddlecloth). The form model is fitted on 2021-01 to 2024-05, the blend on 2024-06 to 2025-05, and both are tested on 2025-06 to 2026-05 in NSW and VIC (8,830 races).
- **Data problem found and fixed: Betfair's selection id is not one per horse.** In these files the same horse usually gets a new selection id in each race (in May 2026, 4,028 of the 4,577 horses that ran more than once had more than one id). The first version matched horses by id, so most horses looked like first starters and the first result below was wrong. Horses are now matched by name, with Australian and NZ horses kept apart, and history starts over after more than two years without a run (names can be reused once a horse retires).
- **Corrected result: the form model learns more, but still adds nothing to the market.** Form alone: log-loss 2.040 against 2.227 for equal chances (the broken version got 2.167). Blend: −0.04 on form and 1.04 on the market, log-loss 1.7546, the same as the market alone. The same across all states (19,445 races: form 2.063, market 1.7940, blend 1.7940). The biggest factors: first starters win less; horses the market liked in recent runs and horses that place often win more; longer gaps and low saddlecloth numbers matter less.
- **Betting check:** the same thin-market trap as the Kash test. NSW/VIC: +6.7% at scheduled-start prices (±12.1%, meaningless) and −19.3% (±8.8%) for the same bets at BSP. All states: +23.3% (±13.2%) and −6.4% (±11.0%) at BSP.
- **Go/stop result: still stop, for Betfair-only data.** Everything in these features comes from Betfair's own prices and results, so the market already knows it. An edge needs information the market underuses, which these files don't have: barrier, jockey and trainer, track condition, sectionals, stewards' reports.
- **Fitting fix:** the first fitting method (fixed-size steps) bounced around without settling on these features and gave nonsense. It was replaced with Newton's method, which settles in 2 passes. Tests still pass, and the Kash result is unchanged.

### Betfair historical price movement data (checked)
- **Free "Basic" tier:** the last traded price every minute, no volumes, for every Australian race since 2016. Needs a Betfair account login; you "buy" each month at $0. Files are TAR archives of compressed JSON stream messages, all readable with Go's standard library.
- **Paid tiers:** "Advanced" (prices and volumes every second, top 3 prices) and "Pro" (every 50 ms, full ladder). Australian customers ask automation@betfair.com.au about Pro.
- **Blocked from the cloud:** Betfair refuses connections from the cloud machine's US location. Downloading this data, and later live betting through the Betfair API, must run from your PC in Australia.
- **Reader built and tested:** `dawg moves` reads the .tar downloads (or single market files) and writes each horse's last traded price 60, 30, 10, 5 and 1 minutes before the scheduled start. It ignores prices traded after the jump and records scratchings and late jumps. Then it compares those prices with BSP. Tested on made-up files in Betfair's published format; **not yet run on a real download.**
- **Why it's worth it:** traded prices at set times (60, 30, 10, 5, 1 minutes before the jump) fix the "could you really get that price?" problem, since a traded price means money was matched there. Price moves (horses firming or drifting) are also a candidate edge to test.

### How much there is to bet on (`dawg scope`, June 2025 to May 2026)
- **About 33 NSW/VIC city races a week** (Randwick, Rosehill, Warwick Farm, Canterbury, Flemington, Caulfield, Moonee Valley, Sandown): 17 in NSW, 15 in VIC, half of them on Saturdays.
- **Money matched per race (median):** VIC city $126k, NSW city $65k, VIC country $39k, NSW country $23k, rest of Australia $34k, NZ $6k. City Saturdays $133k, city midweek $58k. Surprisingly, NSW city races trade about half as much as VIC city races on Betfair.
- **Per horse in a city race, money matched at BSP (median):** favourites (under 3.0) $19k, 3.0 to 6.0 $9k, 6.0 to 11 $5k, 11 to 21 $3k, 21 and over $1.2k. In quiet races (1 in 10) it's about a third of that.
- **What it means for stakes:** if one bet stays under about 5% of a horse's BSP money (a rule of thumb, to be checked in live testing), typical city bets can be $150 to $450 on horses between 3.0 and 21, and $60 on long shots. That's plenty for a starting bank. Country and NZ races are much thinner, which is another reason to bet only city races.

### Live data logger built (`dawg collect`, Phase 4 step A)
- Logs in to the Betfair API with your username, password and free delayed app key, from environment variables (never saved in the repo).
- Every 5 minutes it lists Australian win markets starting in the next 2 hours and keeps the NSW/VIC city races. For each it saves the runner details once, prices (best 3 back and lay, last traded, projected SP) 60, 30, 10, 5 and 1 minutes before the scheduled start, and the result and BSP afterwards, in `data/collect/<date>.jsonl`.
- `dawg collect -check` shows which runner details Betfair fills in for Australian races, which we don't know yet.
- Tested against a fake Betfair built from the formats in Betfair's docs: login, errors, an expired session (logs in once more), each mark saved exactly once, late starts, and one file per day. **Not yet run against the real Betfair.**
- `dawg collected` reads those files back and writes `data/collected.csv`, one row per runner with details, prices at each mark, result and BSP, plus a summary of what was caught. Tested by collecting from the fake Betfair, then reading the files back.
- With the free delayed key, prices lag by up to 3 minutes and there's no matched volume. Betfair may also add a delay to a live key that reads data without betting.

### Punting Form downloader built (`dawg pf`, Phase 4 step B)
- `dawg pf check` asks for one past day's meetings and one meeting's results, and says plainly whether past results are available. That is the day-one go/stop check.
- `dawg pf download` saves every day's meetings list and every Australian and NZ meeting's results (barrier trials skipped) as the raw replies, one request a second. It can be stopped and started again: files already saved are skipped, and meetings without results yet are tried again next time.
- `dawg pf match` links Punting Form runners to Betfair runners by date, race number and horse name (track names differ between the two), and reports the match rate by state. Go/stop: 97% or more.
- The API key is read from the PF_API_KEY environment variable and never printed, saved or shown in errors.
- Tested against a fake server built from Punting Form's published docs. **Not yet run against the real API.** Two things are guesses: the field names for distance and class in results (both likely names are read), and whether past dates work at all (that's what `check` is for).

### Punting Form features built (`dawg train -pf`, Phase 5 with full form)
- 15 features from Punting Form's results, added to the 16 from Betfair's files: last-start margin and place, average margin over 3 starts, settling position in running, barrier (and barrier in races of 1,300 m or less), weight against the race average, apprentice claim, jockey and trainer win rates (pulled towards 10% when they have few rides), step up in class, wet track, how the horse goes wet against dry, and first-up.
- No look-ahead: each day's features come only from earlier days. A test changes a later result and checks that no earlier feature moves. One small caveat: the track condition is the one recorded with the result, which is usually the one announced before the race.
- Horses are followed by Punting Form's runner id, so name reuse and imports don't matter for these features.
- Only races where every runner has a Punting Form result are used, and the Betfair-only model is fitted on the same races, so the comparison shows only what Punting Form adds.
- Tested on a made-up world where barrier matters and the market ignores it: the Punting Form model found it (barrier had the largest negative weight, and the blend beat BSP), and the Betfair-only model didn't. Plain `dawg train` on the real data gives exactly the same numbers as before.
- **Go/stop, set before seeing the real data:** the blend with Punting Form must beat BSP's log-loss on the test year (BSP was 1.7488 on NSW/VIC), or its value bets must return more than 0% at BSP by over two standard errors. If neither, don't pay for a second month.

### Not done yet
- Phase 1 spot-check of 3 races against Betfair's website (the site isn't reachable from the cloud; easy to do by hand).
- Phase 4 onwards needs form data: see "Next data: the plan".
- Running on your PC: install Go 1.24 or newer, then `go run ./cmd/dawg load` after downloading the files into `data/raw/`.

## Open decisions

1. Do you agree with the four recommendations (Betfair main, NSW/VIC city win markets, blend with the market, judge by beating BSP)?
2. ~~Pay $59 for one month of Punting Form Starter?~~ **Yes (December 2026):** you will buy it when you are home on your PC, then run `dawg pf check` first and cancel if past results are not available.
3. Bankroll size and stop rules for Phase 8.
4. Where will the code run: your home PC for anything that talks to Betfair or Punting Form, and the cloud for everything else (pushing to GitHub works now).
