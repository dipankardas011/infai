package memory

import "testing"

// Pairs from Porter's published voc.txt/output.txt, one per suffix rule.
// The port matched all 23,531 words of that list when it was written.
func TestStemMatchesPortersOutput(t *testing.T) {
	for word, want := range map[string]string{
		"blesses": "bless", "abilities": "abil", "abbess": "abbess", "agreed": "agre",
		"abbreviated": "abbrevi", "assembled": "assembl", "authorized": "author", "camping": "camp",
		"falling": "fall", "hissing": "hiss", "accompanying": "accompani", "happy": "happi", "sky": "sky",
		"traditional": "tradit", "temporizer": "tempor", "accommodation": "accommod", "alligator": "allig",
		"forgiveness": "forgiv", "bashfulness": "bash", "covetousness": "covet", "certificate": "certif",
		"accusative": "accus", "moralize": "moral", "alphabetical": "alphabet", "baleful": "bale",
		"goodness": "good", "abundance": "abund", "absence": "absenc", "adriatic": "adriat",
		"accessible": "access", "abundant": "abund", "abatement": "abat", "dependent": "depend",
		"admission": "admiss", "adoption": "adopt", "anjou": "anjou", "baptism": "baptism", "abrogate": "abrog",
		"abstemious": "abstemi", "abortive": "abort", "agnize": "agniz", "ampthill": "ampthil",
		"controll": "control", "cease": "ceas", "rate": "rate", "memories": "memori",
	} {
		if got := stem(word); got != want {
			t.Errorf("stem(%q) = %q, want %q", word, got, want)
		}
	}
}

func TestStemPassesThroughWhatItCannotStem(t *testing.T) {
	for _, word := range []string{"café", "дома", "fts5", "as"} {
		if got := stem(word); got != word {
			t.Errorf("stem(%q) = %q, want it unchanged", word, got)
		}
	}
}
