package ledger

import (
	"strings"

	"github.com/samber/lo"
)

// Tag is one key/value pair read from a journal comment, in hledger's
// "key: value" form.
type Tag struct {
	Key   string
	Value string
}

// Tags is a list of tags in the order they were written.
type Tags []Tag

const commentMarkers = ";#"

// ParseTags reads every tag out of one comment line.
//
// Prose before the first tag is not a tag: a comment reading "paid in cash,
// type: Asset" carries one tag, not two.
func ParseTags(comment string) Tags {
	trimmed := strings.TrimSpace(comment)
	if trimmed == "" || !strings.ContainsRune(commentMarkers, rune(trimmed[0])) {
		return nil
	}

	parts := strings.Split(strings.TrimSpace(trimmed[1:]), ",")
	return lo.FilterMap(parts, func(part string, _ int) (Tag, bool) {
		key, value, found := strings.Cut(part, ":")
		key = strings.TrimSpace(key)
		if !found || key == "" || strings.ContainsAny(key, " \t") {
			return Tag{}, false
		}
		return Tag{Key: key, Value: strings.TrimSpace(value)}, true
	})
}

// Get returns the first value for a key, as hledger does when a tag repeats.
func (t Tags) Get(key string) (string, bool) {
	tag, found := lo.Find(t, func(tag Tag) bool { return tag.Key == key })
	return tag.Value, found
}

// Tags are the tags on an account's directive, read from its comments.
func (a AccountDecl) Tags() Tags {
	return lo.FlatMap(a.Comments, func(comment string, _ int) []Tag { return ParseTags(comment) })
}

// Tags are the tags on a transaction, from the comment on its date line and
// from any comment lines beneath it.
func (t Transaction) Tags() Tags {
	tags := ParseTags(t.PayeeComment)
	return append(tags, lo.FlatMap(t.Comments, func(c string, _ int) []Tag { return ParseTags(c) })...)
}
