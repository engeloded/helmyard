package supervisor

import (
	"sync"
	"time"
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
	keyed          time.Time // the last thing that the user did there from Chat
}

func (o *openedMenus) open(id, written string, rows []string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.last == nil {
		o.last = map[string]openedMenu{}
	}
	o.last[id] = openedMenu{written, titleOf(rows), time.Now()}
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
