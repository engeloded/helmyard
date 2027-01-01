package browser

import (
	"context"
	"errors"
)

var ErrControl = errors.New("Take control of Browser to use DevTools")

func (m *Manager) Inspect(ctx context.Context, viewID, login string) (*Inspector, error) {
	m.mu.Lock()
	p := m.controlledPaneLocked(viewID, login)
	if p == nil || p.starting != nil {
		m.mu.Unlock()
		return nil, ErrControl
	}
	target := *p.activeTargetLocked()
	child := p.child
	p.endInspectorLocked()
	epoch := p.inspectorEpoch
	m.mu.Unlock()
	inspector, err := newInspector(ctx, child.pipe, target.ID, func(ctx context.Context) error {
		return child.pipe.call(ctx, target.Session, "Page.reload", nil, nil)
	})
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if p.inspectorEpoch != epoch || ctx.Err() != nil {
		inspector.Close()
		return nil, ErrControl
	}
	p.inspector = inspector
	return inspector, nil
}

func (p *pane) endInspectorLocked() {
	p.inspectorEpoch++
	if p.inspector != nil {
		p.inspector.Close()
		p.inspector = nil
	}
}

func (m *Manager) ReleaseInspector(i *Inspector) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.panes {
		if p.inspector == i {
			p.endInspectorLocked()
			return
		}
	}
}

func (m *Manager) controlledPaneLocked(viewID, login string) *pane {
	for _, p := range m.panes {
		if p.login == login && p.owner == viewID && p.child != nil {
			return p
		}
	}
	return nil
}

func (m *Manager) InspectorAllowed(viewID, login string, i *Inspector) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.controlledPaneLocked(viewID, login)
	return p != nil && (i == nil || p.inspector == i)
}

func (m *Manager) InspectorInput(ctx context.Context, viewID, login string, i *Inspector, msg []byte) ([]byte, error) {
	if !m.InspectorAllowed(viewID, login, i) {
		return nil, ErrControl
	}
	// Closing the inspector on transfer cancels in-flight work and rejects new requests.
	return i.Send(ctx, msg)
}

func (m *Manager) RuntimeBusy() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.job.Running
}
