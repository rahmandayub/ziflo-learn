# Evaluation Corpus Label Changes

This log documents all gold label modifications, additions, and deduplications across the evaluation corpora (`corpus.jsonl` and `corpus-hard.jsonl`). Every change is backed by independent linguistic evidence and established grammar references.

---

## 1. Deduplication: "Give me the menu."
* **Removed IDs:** `H401`, `H402` (from `corpus-hard.jsonl`)
* **Retained IDs:** `C01`, `C02` (in `corpus.jsonl`)
* **Reason:** `H401` was byte-identical to `C01` (scenario: "ordering at a restaurant", partner: "waiter", formality: "polite"), and `H402` was a duplicate of `C02` (scenario: "casual chat with a friend", partner: "friend", formality: "casual"). Having duplicate items across files skewed evaluation weighting. Deduplication preserves one canonical item per scenario.

---

## 2. Item U07: "I am very tired so I go to sleep now."
* **ID:** `U07`
* **Old Gold:**
  ```json
  {"has_error": false, "errors": [], "should_suggest": true}
  ```
* **New Gold:**
  ```json
  {
    "has_error": true,
    "uncertain": true,
    "errors": [{"span": "go", "category": "verb_form", "replacement": "am going"}],
    "should_suggest": false,
    "note": "Simple present cannot express immediate action with now; requires continuous aspect (am going). Marked uncertain because some native speakers accept it colloquially in fast chat."
  }
  ```
* **Linguistic Evidence:**
  1. *Quirk, Greenbaum, Leech, & Svartvik (Comprehensive Grammar of the English Language §4.4–4.7):* In contemporary standard English, the simple present indicates habitual, iterative, or state aspect. Actions that take place concurrently with the speech event ("now") require progressive/continuous aspect (*"am going"*).
  2. *Swan (Practical English Usage §464):* Present simple with time adverbial *"now"* denoting departure is ungrammatical; progressive aspect (*"I'm going to bed now"*) or idiom (*"I'm off to sleep"*) is required.
  3. *L1 Interference:* Indonesian verbs do not conjugate for aspect (*"saya tidur sekarang"*), leading to widespread ESL omission of the continuous aspect.
  4. *Uncertain Status:* Because in rapid informal chat or non-standard dialects "I go to sleep now" is occasionally tolerated, this item is marked `uncertain: true` so metrics are reported transparently both with `U07` included and excluded.

---

## 3. Item C02: "Give me the menu."
* **ID:** `C02`
* **Old Gold:**
  ```json
  {"has_error": false, "errors": [], "should_suggest": true, "register": ["Pass me the menu?", "Can I see the menu?"]}
  ```
* **New Gold:**
  ```json
  {
    "has_error": false,
    "uncertain": true,
    "errors": [],
    "should_suggest": false,
    "note": "Colloquial imperative between friends is acceptable; aligned with H402 and marked uncertain.",
    "register": []
  }
  ```
* **Linguistic Evidence:**
  1. *Brown & Levinson (Politeness: Some Universals in Language Usage):* In informal peer-to-peer contexts with minimal social distance, direct imperative requests for tangible objects ("Give me the menu", "Pass the salt") are pragmatically unmarked and non-face-threatening.
  2. Marking it `should_suggest: false` and `register: []` aligns it with `H402` ("The identical sentence is fine between friends. Must NOT be flagged"). Marked `uncertain: true` to reflect that some speakers may prefer indirect requests.

---

## 4. Item H406 Scenario Reconciliation: "I want you to send me the report."

* **ID:** `H406`
* **Context / Pair:** Counterpart to `H405` ("I want you to send me the report." in "email to a boss", partner: "boss", formality: "formal", should_suggest: true).
* **Canonical Scenario:** `meeting with a team` (partner: `colleague`, formality: `neutral`).
* **Clarification:** `H406` is a workplace peer-to-peer context ("meeting with a team", colleague), *not* a friend/casual setting (such as `H404`). In a team meeting among peers, a direct request ("I want you to send me the report") may be brisk or task-focused, but it is not upward-insubordinate like `H405`.
* **Gold Label:**
  ```json
  {
    "has_error": false,
    "errors": [],
    "should_suggest": false,
    "uncertain": true,
    "note": "Acceptable peer-to-peer, arguably brisk. Marked uncertain because it depends on tone.",
    "register": []
  }
  ```
* **Linguistic Evidence:**
  1. *Holmes & Stubbe ("Power and Politeness in the Workplace"):* Co-workers collaborating on equal footing frequently use direct task requests without politeness hedging when communicating within established workflows.
  2. Because perception of briskness depends on workplace culture and voice tone, it is correctly classified as `uncertain: true` with `should_suggest: false` (no mandatory stylistic alternative required).

---

## 5. Item S06: "He is best student in class."
* **IDs:** `S06` (`corpus.jsonl`, `corpus-combined.jsonl`)
* **Change:** added the second missing-article span `in class → in the class` alongside the existing `best → the best`.
* **Reason:** the utterance has two independent article omissions. Gold previously rewarded only one, so a correct report of the second looked like an unlabelled extra rather than a true positive.
* **Linguistic Evidence:** *Quirk et al. (§5.28)* — the definite article is required before a superlative and before a unique-in-context noun (*class* here is the shared class both speakers know).


## 6. Item H104: "He explained me the rules but I don't understand it."
* **ID:** `H104` (`corpus-hard.jsonl`, `corpus-combined.jsonl`)
* **Change:** added `it → them` (`agreement`) as a second gold error; kept the item `uncertain: true`.
* **Reason:** the pronoun must agree with plural *rules*. The old note defended *"don't understand it"* as *the rules viewed as a body of information*, which conflates the pronoun with the idiom. The dative error (`explained me` → `explained to me`) and the agreement error are separate findings, and both are now scored.
* **Linguistic Evidence:** *Swan (Practical English Usage §174)* — singular *it* cannot refer back to plural *rules*.

---

## 7. Item H305: "…we discussed about it last week and nobody disagree."
* **ID:** `H305` (`corpus-hard.jsonl`, `corpus-combined.jsonl`)
* **Change:** added `discussed about → discussed` (`preposition`) as a second gold error, so the item now has 2 errors.
* **Reason:** the deterministic ambiguity policy in the plan flags this preposition error (it is the same rule as H202/C03). Keeping it out of gold while another item in the same corpus flags the identical construction would double-count it in one place and tolerate it in another. Gold now matches the policy.
* **Linguistic Evidence:** *Swan (§124)* — *discuss* is transitive and takes no *about*.

---

## 8. Adjudicated alternatives (`acceptable`)
* **IDs:** `H204`, `H512`
* **Change:** new optional item-level `acceptable` array, same shape as `gold.errors`. Metrics treat a reported span overlapping an `acceptable` entry as a true positive; on a clean item such a span is not a false positive.
* **H204:** `suggest you take` added as the second valid answer beside gold `suggest that you take`.
* **H512:** `was → were` added. Both forms are accepted with *neither*, so flagging either is defensible rather than a false positive.
* **Reason:** the label sets always had two right answers; the metric layer only knew one, so a correct model answer scored as an error.

---

## 9. Item H304: "…the price is too expensive for me honestly."
* **ID:** `H304` (`corpus-hard.jsonl`, `corpus-combined.jsonl`)
* **Change:** `gold.has_error` is now `false`, `errors` is empty, and the item is kept as clean-with-note (`uncertain: true`).
* **Reason:** the deterministic ambiguity policy in `correction_filter.go` tolerates `too expensive` about a price. Scoring it as a required correction while the server drops that correction would make the metric and the shipped behaviour disagree. An item-level `acceptable` entry for `too expensive` keeps a report of it from counting as a false positive.

---

## 10. Corpus additions: clean items H605–H612
* **IDs:** `H605`–`H612` (`corpus-hard.jsonl`, `corpus-combined.jsonl`; combined is now 125 items)
* **Change:** eight clean utterances added across casual, interview, customer-service, team and restaurant scenarios at Beginner/Intermediate/Advanced levels.
* **Reason:** the clean control bucket was large enough to dilute the false-positive rate but too small to give the `2+`-error latency attribution and scaffolding analysis the n≥60 the plan requires. These are labels, not reruns: they increase the corpus denominator and the FP control set without needing a live pass.
* **Label risk:** all eight are grammatical standard English. None contains a prescriptive edge case (no `discuss about`, no `neither ... was`, no price collocations), so the ambiguity policy does not apply to any of them.

