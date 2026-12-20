package memory

import (
	"strings"
	"unicode"

	"github.com/dipankardas011/infai/pkg/ds"
)

type token struct{ word, term string }

var stopwords = func() *ds.Set[string] {
	set := ds.NewSet[string]()
	for w := range strings.FieldsSeq(`a an the is are was were be been to of in on for and or but if do does did
		i me my we our you your it its this that these those how what why when where which who should can
		could would will may might must with without at by from as so just there here hey hi hello sorry
		bother please about into than then them they he she not no yes use using get keep make thing things
		today doing`) {
		set.Add(w)
	}
	return set
}()

func tokenize(text string) []token {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
	tokens := make([]token, 0, len(words))
	for _, w := range words {
		if !stopwords.Exists(w) {
			tokens = append(tokens, token{word: w, term: stem(w)})
		}
	}
	return tokens
}
