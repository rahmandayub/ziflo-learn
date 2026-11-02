// backend/internal/benchkit/benchkit_test.go
package benchkit

import (
	"os"
	"path/filepath"
	"testing"
)

func argsWith(status string, spans ...[2]string) map[string]any {
	errs := make([]any, 0, len(spans))
	for _, s := range spans {
		errs = append(errs, map[string]any{"original": s[0], "corrected": s[1]})
	}
	return map[string]any{"status": status, "errors": errs}
}

func TestVerdictMatchesKnownError(t *testing.T) {
	_, matched, falsePos := Verdict(argsWith("corrected", [2]string{"using", "use"}), "using")
	if !matched || falsePos {
		t.Error("exact span must match without false positive")
	}
}

func TestVerdictAcceptsNarrowedSpan(t *testing.T) {
	// "a umbrella" reported as "a" -> "an": the model narrowed the phrase.
	_, matched, _ := Verdict(argsWith("corrected", [2]string{"a", "an"}), "a umbrella")
	if !matched {
		t.Error("narrowed span overlapping a content word must match")
	}
}

func TestVerdictRejectsWrongSpan(t *testing.T) {
	reported, matched, _ := Verdict(argsWith("corrected", [2]string{"market", "store"}), "using")
	if matched {
		t.Error("unrelated span must not match")
	}
	if !reported {
		t.Error("a correction record was still produced")
	}
}

func TestVerdictIgnoresIdenticalSpans(t *testing.T) {
	// original == corrected is not an error (the production filter drops it).
	reported, _, falsePos := Verdict(argsWith("correct", [2]string{"go", "go"}), "go")
	if reported || falsePos {
		t.Error("identical spans must not count as a report")
	}
	_, _, falsePos = Verdict(argsWith("correct", [2]string{"", ""}), "")
	if falsePos {
		t.Error("empty errors on a correct sentence must not be a false positive")
	}
}

func TestVerdictFalsePositiveOnCorrectSentence(t *testing.T) {
	_, _, falsePos := Verdict(argsWith("corrected", [2]string{"likes", "like"}), "")
	if !falsePos {
		t.Error("reported error on a correct sentence is a false positive")
	}
	_, _, falsePos = Verdict(argsWith("correct"), "")
	if falsePos {
		t.Error("clean correct sentence must not be a false positive")
	}
}

func TestReadAloudDetectsRecitation(t *testing.T) {
	original := "Yesterday I go to the market."
	corrected := "Yesterday I went to the market."
	if !ReadAloud("Yesterday I went to the market, that is the correct form.", original, corrected) {
		t.Error("reciting the corrected sentence must count as read-aloud")
	}
	if !ReadAloud("Note that you should say yesterday I went to the market every time.", original, corrected) {
		t.Error("4+ consecutive corrected words carrying the fix must count as read-aloud")
	}
}

func TestReadAloudAllowsNaturalEcho(t *testing.T) {
	original := "Yesterday I go to the market."
	corrected := "Yesterday I went to the market."
	if ReadAloud("Oh nice, the market sounds fun! Tell me more.", original, corrected) {
		t.Error("topic echo without the changed word must not count as read-aloud")
	}
	if ReadAloud("Sure, you can visit the market tomorrow.", original, corrected) {
		t.Error("4-word topic overlap without the changed word must not count")
	}
	if ReadAloud("", original, corrected) {
		t.Error("no speech must not count as read-aloud")
	}
	if ReadAloud("Great, tell me more about it!", original, "") {
		t.Error("empty correction must not count as read-aloud")
	}
}

func TestReadAloudTinyChangesFallBackToRun(t *testing.T) {
	// "There is many people here." -> "There are many people here.": the only
	// changed word is tiny, so any 4-word run of the correction counts.
	original := "There is many people here."
	corrected := "There are many people here."
	if !ReadAloud("I hear you, there are many people here today.", original, corrected) {
		t.Error("4-word run must count when no changed word is bigger than 2 chars")
	}
}

func TestLoadManifestReadsEntries(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "manifest.json")
	content := `[{"file":"01.pcm","text":"She don't like coffee.","want_err":"don't","category":"verb_form"}]`
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	entries, err := LoadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].WantErr != "don't" || entries[0].Text == "" {
		t.Errorf("unexpected entries: %+v", entries)
	}
	if _, err := LoadManifest(filepath.Join(dir, "missing.json")); err == nil {
		t.Error("missing manifest must error")
	}
}

// A 4-word topic overlap that carries none of the changed words is
// conversational echo, not a recitation: "you arrived at the airport
// yesterday" repeats the sentence frame but not the fix ("at five").
func TestReadAloudTopicEchoWithoutFixIsNotReadAloud(t *testing.T) {
	original := "I arrived in the airport at 5."
	corrected := "I arrived at the airport at five."
	if ReadAloud("Oh nice, you arrived at the airport yesterday!", original, corrected) {
		t.Error("topic echo without any changed word must not count as read-aloud")
	}
	if !ReadAloud("You should say: I arrived at the airport at five.", original, corrected) {
		t.Error("echo carrying the fix must count as read-aloud")
	}
}
