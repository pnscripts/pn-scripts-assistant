package llm

import (
	"errors"
	"unicode"
)

// CutShort is said under an answer cut at the limit (OutOfRoom), to somebody
// who wrote asked: it looks finished otherwise, and a small model that
// repeats itself is stopped only there.
func CutShort(asked string) string {
	if saysBulgarian(asked) {
		return "Отговорът е прекъснат тук, защото стана твърде дълъг. Попитайте за една част от него."
	}

	return "The answer was cut off here, because it had become too long. Ask for one part of it."
}

// ErrCutShort is the same where an answer without its end is of no use.
func ErrCutShort(asked string) error {
	if saysBulgarian(asked) {
		return errors.New("Моделът не завърши, защото отговорът му стана твърде дълъг. Опитайте пак или изберете друг модел.")
	}

	return errors.New("the model did not finish, because its answer became too long; try again, or choose another model")
}

// WorkCutShort is the same under the words after work that was done.
func WorkCutShort(asked string) string {
	if saysBulgarian(asked) {
		return "Тези думи са прекъснати тук и работата може да не е довършена. Прегледайте промените, преди да ги приемете."
	}

	return "These words were cut off here, and the work may be unfinished. Look at the changes before you accept them."
}

// saysBulgarian is tools.SaysBulgarian, which this package cannot ask.
func saysBulgarian(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Cyrillic, r) {
			return true
		}
	}

	return false
}
