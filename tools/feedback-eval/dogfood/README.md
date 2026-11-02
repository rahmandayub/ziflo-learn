# Enhancement dogfooding log

Single-user, local-only review of whether the style ("More natural") card
earns its ~1,000 tokens/turn.

## How it works

While **Settings → Style suggestions** is ON, the app logs one row per turn
that carried an enhancement card:

| field | meaning |
|---|---|
| `turn` | client turn id — identifies the turn, nothing more |
| `action` | `expanded` (Why opened on an enhancement turn), `dismissed` (Hide clicked), `ignored` (a newer turn arrived with no interaction) |
| `alts` | how many alternatives the card showed |
| `corrected` | whether a correction card was shown alongside |
| `ts` | unix ms |

By construction the log carries **no text**: no sentences, no alternatives,
no error spans. First action per turn wins.

## Review workflow

1. Dogfood a session with style suggestions ON.
2. In devtools console: `copy(localStorage.getItem('ziflo.enhancementDogfood.v1'))`
3. Save the clipboard into `dogfood/<name>.json` in this directory (gitignored).
4. Count `expanded` vs `dismissed` vs `ignored`. Sustained `ignored`/`dismissed`
   means the card is noise; sustained `expanded` means it earns its tokens.

Related rollout metric: enhancement open rate >= 15%, dismiss rate < 30%
(see `../ROLLOUT.md`).
