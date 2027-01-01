package supervisor

import (
	"strings"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
)

// menuDraws is how long a menu may take to show another title: after its command, as while it is
// loading, and after a key from Chat, which can lead to a part of it.
var menuDraws = 5 * time.Second

// openedMenus knows the menu that a command from Chat opened in each session, for agents that do
// not tell what holds them. It is that menu only while the conversation stands where it stood and
// the screen has its title: anything else can be a question of the agent.
type openedMenus struct {
	mu   sync.Mutex
	last map[string]openedMenu
}

type openedMenu struct {
	written, title string
	// above is the end of the conversation, see withoutAbove.
	above string
	keyed time.Time // the last thing that the user did there from Chat
}

func (o *openedMenus) open(id, written, above string, rows []string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.last == nil {
		o.last = map[string]openedMenu{}
	}
	o.last[id] = openedMenu{written, titleOf(withoutAbove(rows, above)), above, time.Now()}
}

// A menu opened by a Chat command proves that this pane has already had a composer.
func (s *Supervisor) rememberMenu(to recipient, written string, shown harness.Screen) {
	id := to.row.ID
	s.boxSeen.Store(id, to.pane.PID)
	s.menus.open(id, written, s.said.above(id), shown.Rows())
}

// above is what the conversation ends with above the menu, "" when that is not known.
func (o *openedMenus) above(id, written string) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if menu := o.last[id]; menu.written == written {
		return menu.above
	}
	return ""
}

// withoutAbove returns the rows below the end of the conversation, which is without white space and
// was read before the menu came. Codex has no rule between them, and rows of a conversation can be
// as far from the edge as a menu's. When exactly that end is not there, all rows are returned, and
// also when nothing at the edge is in sight above it: it can be the menu's own title then.
func withoutAbove(rows []string, above string) []string {
	if above == "" {
		return rows
	}
	read, part := "", dialogPart(rows)
	if len(part) == len(rows) {
		return rows
	}
	for i, row := range part {
		if read += harness.Bare(row); read == above {
			return part[i+1:]
		}
		if !strings.HasPrefix(above, read) {
			break
		}
	}
	return rows
}

func (o *openedMenus) close(id string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.last, id)
}

// key notes that the user pressed one in the menu.
func (o *openedMenus) key(id string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if menu, ok := o.last[id]; ok {
		menu.keyed = time.Now()
		o.last[id] = menu
	}
}

// is reports that these rows are the menu, and forgets one that is gone.
func (o *openedMenus) is(id, written string, rows []string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	menu, ok := o.last[id]
	if !ok {
		return false
	}
	title := titleOf(rows)
	if written != menu.written || title != menu.title && time.Since(menu.keyed) > menuDraws {
		delete(o.last, id)
		return false
	}
	menu.title = title
	o.last[id] = menu
	return true
}
