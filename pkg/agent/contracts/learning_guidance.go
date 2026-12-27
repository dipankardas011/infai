package contracts

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	MaxGuidanceWrong   = 150
	MaxGuidanceInstead = 250
)

type LearningGuidance struct {
	Wrong   string `json:"wrong"`
	Instead string `json:"instead,omitempty"`
}

func (g LearningGuidance) Reason() (string, error) {
	wrong, instead := strings.TrimSpace(g.Wrong), strings.TrimSpace(g.Instead)
	if wrong == "" {
		return "", errors.New("guidance must say what is wrong")
	}
	if n := utf8.RuneCountInString(wrong); n > MaxGuidanceWrong {
		return "", fmt.Errorf("guidance: what is wrong is %d characters; the limit is %d", n, MaxGuidanceWrong)
	}
	if n := utf8.RuneCountInString(instead); n > MaxGuidanceInstead {
		return "", fmt.Errorf("guidance: what to understand instead is %d characters; the limit is %d", n, MaxGuidanceInstead)
	}

	reason := "What is wrong: " + wrong
	if instead != "" {
		reason += "\nWhat to understand instead: " + instead
	}
	return reason, nil
}
