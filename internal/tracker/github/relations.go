package github

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// fieldMilestone is the one field that only this source has.
const fieldMilestone = "milestone"

// What the fields are called, on a ticket and in its history.
const (
	nameDepends   = "Blocked by"
	nameMembers   = "Sub-issues"
	nameParent    = "Parent issue"
	nameMilestone = "Milestone"
)

const (
	messageKey       = "Name an issue as owner/repo#12, or as #12 in the same repository."
	messageElsewhere = "%s is not among the boards of this project. Add it to \"boards\" in the configuration, and try again."
	messageRelation  = "GitHub refused this. An issue has one parent and at most 100 sub-issues, waits for at most 50 others, and can neither hold nor wait for itself in a circle."
	messageNotYours  = "Your login may not change this on this issue. Ask the owners of the repository for the right to triage issues."
)

// isRelation says whether the field names other issues.
func isRelation(field string) bool {
	return field == tracker.FieldDepends || field == tracker.FieldMembers || field == tracker.FieldParent
}

// related reads the key of another issue, where #12 or 12 is one of home's repository.
func related(home, text string) (issueKey, error) {
	text = strings.TrimSpace(text)
	if !strings.Contains(text, "/") {
		text = home + "#" + strings.TrimPrefix(text, "#")
	}
	k, err := parseKey(text)
	if err != nil {
		return k, tracker.Fail(tracker.Invalid, messageKey)
	}
	return k, nil
}

// near says whether the issue is in home or in one of the boards' repositories.
func (s *Source) near(home string, k issueKey) bool {
	return slices.ContainsFunc(append([]string{home}, s.Repos...), func(repo string) bool { return strings.EqualFold(repo, k.repo()) })
}

// other looks up the issue at the other end of a new relation. It is in one of the boards' repositories
// or in home, that of the issue itself, where #12 is enough. Any other is refused before GitHub is asked.
func (s *Source) other(ctx context.Context, home, text string) (*issue, error) {
	k, err := related(home, text)
	if err != nil {
		return nil, err
	}
	if !s.near(home, k) {
		return nil, tracker.Fail(tracker.Invalid, fmt.Sprintf(messageElsewhere, k.repo()))
	}
	i := &issue{}
	if err := s.issue(ctx, k, refFields+` parent{`+refFields+`}`, i); err != nil {
		return nil, err
	}
	if i.key() == "" || i.ID == "" {
		return nil, broken()
	}
	return i, stays(k.repo(), i.Repository.Name)
}

// mayRelate says whether the login can give the issue a parent, sub-issues and blockers.
func mayRelate(i *issue) bool { return canTriage(i.Repository.Permission) && !i.Repository.Archived }

func canTriage(permission string) bool {
	return slices.Contains([]string{"ADMIN", "MAINTAIN", "WRITE", "TRIAGE"}, permission)
}

// current reads the issue right before it is changed, where it is still in the repository asked for.
func (s *Source) current(ctx context.Context, k issueKey) (*issue, error) {
	i := &issue{}
	if err := s.issue(ctx, k, detailFields, i); err != nil {
		return nil, err
	}
	return i, stays(k.repo(), i.Repository.Name)
}

// relate changes what an issue holds, what holds it, or what it waits for. The other issue is looked
// up first, so that nothing comes between the look at this one and the change.
func (s *Source) relate(ctx context.Context, k issueKey, c tracker.Change) (*tracker.Conflict, error) {
	var other *issue
	if name := c.Add + strings.TrimSpace(c.To); name != "" {
		var err error
		if other, err = s.other(ctx, k.repo(), name); err != nil {
			return nil, err
		}
	}
	i, err := s.current(ctx, k)
	if err != nil {
		return nil, err
	}
	switch {
	case !slices.Contains(editable(i), c.Field):
		return nil, tracker.Fail(tracker.Forbidden, messageNotYours)
	case unread(i, c.Field):
		return nil, broken()
	case other != nil && other.key() == i.key():
		return nil, tracker.Fail(tracker.Invalid, "An issue can neither hold nor wait for itself. Choose another one.")
	}
	if c.Field == tracker.FieldParent {
		return s.hold(ctx, i, other, c)
	}
	return s.entry(ctx, i, other, c)
}

// hold gives the issue another parent, or none. What GitHub says of the issue itself is checked, and
// not what it says of the parent.
func (s *Source) hold(ctx context.Context, i, parent *issue, c tracker.Change) (*tracker.Conflict, error) {
	now := i.held()
	c.To = ""
	if parent != nil {
		c.To = parent.key()
	}
	if conflict := tracker.Differs(c, now, now); conflict != nil || c.To == now {
		return conflict, nil
	}
	input := map[string]any{"subIssueId": i.ID}
	call, kind := "removeSubIssue", "RemoveSubIssueInput"
	if parent != nil {
		call, kind = "addSubIssue", "AddSubIssueInput"
		// Only what the user saw is replaced.
		input["issueId"], input["replaceParent"] = parent.ID, now != ""
	} else {
		input["issueId"] = i.Parent.value.ID
	}
	after, err := s.Client.mutate(ctx, call, kind, "subIssue", input)
	switch {
	case err != nil:
		return nil, refusedRelation(err)
	case after.key() != i.key() || unread(after, c.Field):
		return nil, unconfirmed()
	case after.held() != c.To:
		return notTaken(c, after.held())
	}
	return nil, nil
}

// entry adds one to the issue's sub-issues or to what it waits for, or takes one away.
func (s *Source) entry(ctx context.Context, i, other *issue, c tracker.Change) (*tracker.Conflict, error) {
	before := listed(i, c.Field)
	var target *reference
	var err error
	if other != nil {
		target, err = added(before, other, c.Field)
	} else {
		target, err = s.taken(ctx, i, before, c)
	}
	if target == nil || err != nil {
		return nil, err
	}
	call, kind, id := entryCall(c)
	after, err := s.Client.mutate(ctx, call, kind, "issue", map[string]any{"issueId": i.ID, id: target.ID})
	if err != nil {
		return nil, refusedRelation(err)
	}
	now := listed(after, c.Field)
	there := now.find(target.key()) != nil
	switch {
	case after.key() != i.key() || unread(after, c.Field):
		return nil, unconfirmed()
	case there == (c.Add != "") && (there || now.whole()):
		return nil, nil
	case !there && !now.whole():
		return nil, s.confirm(ctx, i, target, c)
	}
	return notTaken(c, value(after, c.Field))
}

// entryCall is what GitHub calls the change, and the issue at its other end.
func entryCall(c tracker.Change) (call, kind, id string) {
	call, kind, id = "BlockedBy", "BlockedByInput", "blockingIssueId"
	if c.Field == tracker.FieldMembers {
		call, kind, id = "SubIssue", "SubIssueInput", "subIssueId"
	}
	if c.Add != "" {
		return "add" + call, "Add" + kind, id
	}
	return "remove" + call, "Remove" + kind, id
}

// added is the issue to add, nil where somebody did the same.
func added(before references, other *issue, field string) (*reference, error) {
	if before.find(other.key()) != nil {
		return nil, nil
	}
	if field == tracker.FieldMembers {
		if unread(other, tracker.FieldParent) {
			return nil, broken()
		}
		if other.Parent.value != nil {
			return nil, tracker.Fail(tracker.Invalid, heldAlready(other))
		}
	}
	return &other.reference, nil
}

// taken is the issue to take away, nil where it is gone already.
func (s *Source) taken(ctx context.Context, i *issue, before references, c tracker.Change) (*reference, error) {
	k, err := related(i.Repository.Name, c.Remove)
	if err != nil {
		return nil, err
	}
	if target := before.find(k.key()); target != nil || before.whole() {
		return target, nil
	}
	if s.near(i.Repository.Name, k) {
		// It can be gone already, which the list does not say.
		if gone, err := s.parted(ctx, k, i.key(), c.Field); gone || stops(err) {
			return nil, err
		}
	}
	return nil, tracker.Fail(tracker.NotFound, "Your login may not see all that is there, and not this one. Look at the issue on GitHub.")
}

// confirm looks at the other issue after a change whose outcome the list does not show, as it is not
// whole: what the other issue says itself counts.
func (s *Source) confirm(ctx context.Context, i *issue, target *reference, c tracker.Change) error {
	k, err := parseKey(target.key())
	if err != nil || c.Remove == "" {
		return unconfirmed()
	}
	switch gone, err := s.parted(ctx, k, i.key(), c.Field); {
	case gone:
		return nil
	case stops(err):
		// The reason is told, and the change may have happened all the same.
		out := *tracker.As(err)
		out.Unsure = true
		return &out
	}
	return unconfirmed()
}

// stops says whether the error is one that the next request would meet too.
func stops(err error) bool {
	return err != nil && slices.Contains([]tracker.Reason{tracker.Login, tracker.Limited, tracker.NotSetUp, tracker.Unreachable, tracker.Timeout}, tracker.As(err).Reason)
}

// parted asks the other issue whether it has no such relation to this one. Only a clear answer counts.
func (s *Source) parted(ctx context.Context, other issueKey, this, field string) (bool, error) {
	o := &issue{}
	if err := s.issue(ctx, other, refFields+` parent{`+refFields+`} blocking(first:100){totalCount nodes{`+refFields+`}}`, o); err != nil {
		return false, err
	}
	if field == tracker.FieldMembers {
		return !unread(o, tracker.FieldParent) && (o.Parent.value == nil || o.held() != "" && !strings.EqualFold(o.held(), this)), nil
	}
	return o.Blocking.whole() && o.Blocking.find(this) == nil, nil
}

func heldAlready(i *issue) string {
	if parent := i.held(); parent != "" {
		return fmt.Sprintf("%s is a part of %s already. Take it out there first, or change the parent on the page of %s.", i.key(), parent, i.key())
	}
	return i.key() + " is a part of another issue already. Take it out there first."
}

// listed are the issues that a field of several names.
func listed(i *issue, field string) references {
	if field == tracker.FieldMembers {
		return i.SubIssues
	}
	return i.BlockedBy
}

// find returns the issue of that key, nil if it is not shown.
func (r references) find(key string) *reference {
	for _, one := range r.Nodes {
		if one.key() != "" && strings.EqualFold(one.key(), key) {
			return one
		}
	}
	return nil
}

// whole says that every one is shown.
func (r references) whole() bool { return r.Nodes != nil && len(r.refs()) >= r.Total }

func unconfirmed() error {
	return &tracker.Error{Reason: tracker.Broken, Message: messageBroken, Unsure: true}
}

// refusedRelation says what can be wrong where GitHub only says that something is.
func refusedRelation(err error) error {
	if e := tracker.As(err); e.Reason == tracker.Invalid {
		return tracker.Fail(tracker.Invalid, messageRelation)
	}
	return err
}

// milestone looks up an open milestone by its title. One that there is not is an error, so that none
// is set by a slip.
func (s *Source) milestone(ctx context.Context, repo, title string) (milestone, error) {
	owner, name, _ := strings.Cut(repo, "/")
	type list struct {
		Nodes []milestone `json:"nodes"`
	}
	var answer struct {
		Repository *struct {
			// A search by words finds one among many, and the first hundred those whose title is no words.
			Named, First *list
		} `json:"repository"`
	}
	const query = `query($o:String!,$n:String!,$m:String!){repository(owner:$o,name:$n){
 named:milestones(first:100,states:OPEN,query:$m){nodes{id title}} first:milestones(first:100,states:OPEN){nodes{id title}}}}`
	if err := s.Client.query(ctx, query, map[string]any{"o": owner, "n": name, "m": title}, &answer); err != nil {
		return milestone{}, err
	}
	if answer.Repository == nil || answer.Repository.Named == nil || answer.Repository.First == nil {
		return milestone{}, broken()
	}
	all := slices.Concat(answer.Repository.Named.Nodes, answer.Repository.First.Nodes)
	for _, same := range []func(a, b string) bool{func(a, b string) bool { return a == b }, strings.EqualFold} {
		if at := slices.IndexFunc(all, func(m milestone) bool { return m.ID != "" && same(m.Title, title) }); at >= 0 {
			return all[at], nil
		}
	}
	return milestone{}, tracker.Fail(tracker.Invalid, fmt.Sprintf("%s has no open milestone %q. Choose another, or make it on GitHub first.", repo, tracker.Clean(title, tracker.MaxWord)))
}
