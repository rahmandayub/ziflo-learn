# Suggestion quality rubric (1-5 per axis)

The metrics in `metrics.py` measure whether feedback is *present* and whether it
*overlaps* the gold span. They say nothing about whether an alternative is any
good. This rubric scores that, one axis at a time, so a low score points at a
specific defect instead of "the suggestions feel bad".

Each axis is scored independently. A suggestion is not one number: a perfectly
natural rewrite can be pitched at the wrong level, and a level-appropriate one
can lose the learner's meaning.

## Axes

### 1. Appropriateness to scenario and formality
Does the alternative fit the situation it was offered for?

| Score | Meaning |
|---|---|
| 5 | Exactly right for this scenario; you could use it unchanged |
| 4 | Fine, slightly off in tone but usable |
| 3 | Understandable, but the register does not match the situation |
| 2 | Clearly the wrong register (casual to a boss, formal to a friend) |
| 1 | Socially inappropriate or confusing in this situation |

### 2. Naturalness of the alternative
Would a native speaker say this?

| Score | Meaning |
|---|---|
| 5 | A native speaker would say exactly this |
| 4 | Natural, a slight preference for another wording |
| 3 | Grammatical but stiff or bookish |
| 2 | Clearly non-native phrasing |
| 1 | Ungrammatical or unintelligible |

### 3. Meaning preserved
Does the alternative say what the learner meant?

| Score | Meaning |
|---|---|
| 5 | Identical meaning, nothing added or lost |
| 4 | Same core meaning, small nuance shift |
| 3 | Meaning drifts noticeably |
| 2 | Meaning materially changed |
| 1 | Different sentence, or answers a different question |

### 4. Level-appropriate for the learner's CEFR band
Is this within reach for a learner at the stated level?

| Score | Meaning |
|---|---|
| 5 | Pitched perfectly: learnable now, slightly stretching |
| 4 | Slightly easy or slightly hard, still useful |
| 3 | Noticeably above or below the level |
| 2 | Far above (unusable) or far below (no learning) |
| 1 | Completely mismatched to the level |

### 5. Explanation clarity (`why_better` / `when_to_use`)
Does the learner understand *why* this is better and *when* to use it?

| Score | Meaning |
|---|---|
| 5 | Names the specific improvement and the situation, in plain words |
| 4 | Clear, slightly vague |
| 3 | Generic ("more natural") without saying what changed |
| 2 | Vague or restates the sentence |
| 1 | Missing, wrong, or circular |

## How the judge is used

`judge.py` sends one output at a time to a model with this rubric and the
scenario, level and learner sentence, and asks for five integers plus a short
justification per axis. It does not see the gold label, so it cannot reward
agreeing with the label.

Judge scores are **not** ground truth. They are a screening signal, calibrated
against the human sheet (`make judge-sample` writes it). The report must state:

- the judge model and prompt version
- how many outputs were sampled
- the human-vs-judge disagreement rate on that sample

## Known limitations

- **Style preference is not universal.** Two competent raters disagree on
  naturalness about 15-20% of the time in this kind of task. A judge score of 3
  versus 4 is not a defect.
- **The judge is the same family of model that produced the output.** It shares
  the generator's blind spots, so it will over-rate fluent-but-wrong text.
  This is why the human sheet exists.
- **One alternative is judged in isolation.** Whether it is the *best* of the
  offered alternatives is a different question, not scored here.
- **CEFR band is declared, not measured.** The rubric checks fit to the stated
  level, not whether that level is accurate.
