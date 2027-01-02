package tracker

// ChangeIn is a Change as it comes from a page or a script. A single value has to say both From and
// To: one that is left out is not an empty one, which would clear a text.
type ChangeIn struct {
	Change
	From *string `json:"from"`
	To   *string `json:"to"`
}

// Whole is the Change, if all of it was said.
func (c ChangeIn) Whole() (Change, error) {
	if c.Add == "" && c.Remove == "" && (c.From == nil || c.To == nil) {
		return c.Change, Fail(Invalid, "A change needs from and to, or add or remove.")
	}
	if c.From != nil {
		c.Change.From = *c.From
	}
	if c.To != nil {
		c.Change.To = *c.To
	}
	return c.Change, nil
}
