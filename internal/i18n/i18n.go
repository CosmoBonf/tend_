// Package i18n is the language tend's own words are shown in.
//
// The English text in the code is the key: T("close pane") is "fechar
// painel" in Portuguese, and "close pane" in English or where the catalogue
// has no entry. So the code still reads as what it draws, and a text with no
// translation is shown in English rather than as a key or a blank.
//
// Only what tend says is translated. A space's name, a file's, what an agent
// wrote and what a program answered are drawn as they are, so T is called on
// the fixed pieces of a sentence and never on the whole of one that has a
// name in it: a space called "files" stays "files".
package i18n

import (
	"strings"
	"sync/atomic"
)

// The languages, as `[ui] language` names them.
const (
	English    = "en"
	Portuguese = "pt-BR"
)

// Languages are those there are, with their names in themselves.
var Languages = []struct{ Code, Name string }{
	{English, "English"},
	{Portuguese, "Português"},
}

// current is the catalogue in use, nil for English. Atomic because reloading
// the settings changes it while the screen is drawn.
var current atomic.Pointer[map[string]string]

// Canonical is the code of a language as a person may have written it, and
// whether it is one tend has. Nothing written is English.
func Canonical(name string) (string, bool) {
	switch strings.ReplaceAll(strings.ToLower(strings.TrimSpace(name)), "_", "-") {
	case "", "en", "en-us", "en-gb", "english":
		return English, true
	case "pt", "pt-br", "pt-pt", "portuguese", "português":
		return Portuguese, true
	}
	return "", false
}

// Set changes the language. One tend does not have is English.
func Set(name string) {
	if code, _ := Canonical(name); code == Portuguese {
		current.Store(&portuguese)
		return
	}
	current.Store(nil)
}

// Language is the code of the one in use.
func Language() string {
	if current.Load() == nil {
		return English
	}
	return Portuguese
}

// T is text in the language in use.
func T(text string) string {
	catalogue := current.Load()
	if catalogue == nil {
		return text
	}
	out, _ := translate(*catalogue, text)
	return out
}

// In is T for a word that means two things: "open" is "abrir" on a button
// and "aberta" as the state of an issue. context says which one this is, and
// the catalogue holds it as "state|open"; a context it has nothing for is
// the plain word.
func In(context, text string) string {
	if catalogue := current.Load(); catalogue != nil {
		if out, ok := (*catalogue)[context+"|"+text]; ok {
			return out
		}
	}
	return T(text)
}

// Lines is T of each line.
func Lines(lines []string) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = T(line)
	}
	return out
}

// Reason is why something failed, in the language in use where tend has the
// words. An error is made of pieces ("saving: already exists"), some of them
// another program's, so each piece is looked up whole and otherwise kept.
func Reason(text string) string {
	catalogue := current.Load()
	if catalogue == nil {
		return text
	}
	if out, ok := (*catalogue)[text]; ok {
		return out
	}
	pieces := strings.Split(text, ": ")
	for i, piece := range pieces {
		if out, ok := (*catalogue)[piece]; ok {
			pieces[i] = out
		}
	}
	return strings.Join(pieces, ": ")
}

// Yes is whether what was typed agrees to something that cannot be undone:
// the whole word, in either language, since the hand types the one it knows.
func Yes(text string) bool {
	text = strings.TrimSpace(text)
	return strings.EqualFold(text, "yes") || strings.EqualFold(text, "sim")
}

// translate looks text up, and reports whether all of it was found. What is
// not there whole is tried without the spaces around it, without a button's
// brackets, and as the pieces a line of hints is made of ("enter open · esc
// close"), so that the catalogue holds each piece once.
func translate(catalogue map[string]string, text string) (string, bool) {
	if out, ok := catalogue[text]; ok {
		return out, true
	}
	if core := strings.TrimSpace(text); core != text {
		if core == "" {
			return text, true
		}
		at := strings.Index(text, core)
		out, ok := translate(catalogue, core)
		return text[:at] + out + text[at+len(core):], ok
	}
	if inner, ok := strings.CutPrefix(text, "[ "); ok {
		if inner, ok := strings.CutSuffix(inner, " ]"); ok {
			out, found := translate(catalogue, inner)
			return "[ " + out + " ]", found
		}
	}
	if pieces := strings.Split(text, " · "); len(pieces) > 1 {
		all := true
		for i, piece := range pieces {
			out, ok := translate(catalogue, piece)
			pieces[i] = out
			all = all && ok
		}
		return strings.Join(pieces, " · "), all
	}
	// Signs, numbers and a format's verbs alone are the same in any language.
	return text, !hasWords(text)
}

func hasWords(text string) bool {
	letters := 0
	verb := false
	for _, r := range text {
		switch {
		case verb:
			verb = strings.ContainsRune("0123456789.+-#", r)
		case r == '%':
			verb = true
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
			letters++
		}
	}
	return letters > 1
}

// Covered reports whether all of text is in the Portuguese catalogue.
func Covered(text string) bool {
	_, ok := translate(portuguese, text)
	return ok
}
