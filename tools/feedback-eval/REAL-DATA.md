# Real-data path

The synthetic corpus cannot answer "does this work for real learners". It was
written by the same agent that built the feedback system, so it over-represents
the errors the prompt was tuned to catch. This is the path to a labelled set
that is not.

## Why there is no database to sample

The backend stores no transcripts. That is deliberate: the logger's deny-list
(`backend/internal/obs/log.go`) drops `text`, `transcript`, `original`,
`corrected`, `payload` and `message` at the sink, so no turn text reaches disk
or a log store. There is no table to query, and there should not be one.

The only durable record of a real turn is the browser's own saved-corrections
list (`ziflo.savedCorrections` in `localStorage`), which a learner populated by
tapping save. That is a convenience copy, not a data pipeline.

## Producing an input

In the app, with the learner's consent, run in the browser console:

```js
copy(JSON.stringify(localStorage.getItem('ziflo.savedCorrections')))
```

Paste into a file. Any JSON array of objects carrying `original` or `text`
works too, so a future export from the backend can be fed in unchanged.

## Sampling and anonymizing

```bash
python3 tools/feedback-eval/sample_real_turns.py \
    --input ~/saved.json --n 100 \
    --out tools/feedback-eval/real-data/labeling-sheet.csv
```

The script:

- samples `--n` turns with a fixed seed
- scrubs emails, phone numbers (intl and local), URLs, @handles, card- and
  IBAN-like digit runs, and postcodes
- infers names from the text (capitalized mid-sentence words that are not in a
  stoplist) and replaces them with `[NAME]`; `--names a,b` adds known ones
- writes a CSV with **blank** annotation columns: `has_error`, `error_spans`,
  `should_suggest`, `register_ok`, `annotator_note`

It refuses to write outside `tools/feedback-eval/real-data/` (or a
`*.review.csv`) unless `--force` is passed, so a typo cannot drop learner text
into a tracked directory. Use `--dry-run` to inspect the first rows without
writing anything.

## What this does and does not guarantee

Anonymization here is pattern-based. It removes the obvious identifiers; it
cannot promise that no re-identifying detail remains (an unusual job, a
distinctive situation, a place name). **Read the sheet before sharing it.**

The output path is gitignored. Never commit a labeling sheet, and never commit
an annotated version of one: the annotations are still about real people.

## Using the result

Once annotated, the sheet can be converted into corpus-shaped JSONL and run
through the same harness with `ZIFLO_EVAL_CORPUS`. Items a human marked
`should_suggest` and items they disagreed with are the valuable ones: they are
where the synthetic corpus is most likely to be wrong.

Do not merge real items into `corpus.jsonl`. Keep them separate, so a report
can always say which numbers came from synthetic data and which from humans.
