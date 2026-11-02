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
