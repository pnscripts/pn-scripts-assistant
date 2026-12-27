package agent

import "context"

/*
 * preface is what the program itself says before anything the model says in
 * a turn: shown while the answer is still being written, said out loud
 * before its first sentence, and over the card when the turn ends with one.
 * The caller puts it before the finished answer.
 */
type preface struct {
	line string
	said bool
}

type prefaceKey struct{}

// WithPreface is ctx for a turn whose answer begins with this line; an empty
// one changes nothing.
func WithPreface(ctx context.Context, line string) context.Context {
	if line == "" {
		return ctx
	}

	return context.WithValue(ctx, prefaceKey{}, &preface{line: line})
}

func prefaceIn(ctx context.Context) *preface {
	p, _ := ctx.Value(prefaceKey{}).(*preface)

	return p
}

// text is the line as it stands before an answer, empty when there is none.
func (p *preface) text() string {
	if p == nil {
		return ""
	}

	return p.line + "\n\n"
}

// once is text the first time it is asked for: a turn may ask its model
// several times, and it is said out loud once.
func (p *preface) once() string {
	if p == nil || p.said {
		return ""
	}

	p.said = true

	return p.text()
}
