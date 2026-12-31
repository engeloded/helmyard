package browser

import (
	"context"
	"errors"
)

var ErrControl = errors.New("Take control of Browser to use DevTools")

func (m *Manager) Inspect(ctx context.Context, viewID, login string) (*Inspector, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.ownsLocked(viewID, login) {
		return nil, ErrControl
	}
	target := *m.activeTargetLocked()
	child := m.child
	m.endInspectorLocked()
	inspector, err := newInspector(ctx, child.pipe, target.ID, func(ctx context.Context) error {
		return child.pipe.call(ctx, target.Session, "Page.reload", nil, nil)
	})
	if err == nil {
		m.inspector = inspector
	}
	return inspector, err
}

func (m *Manager) endInspectorLocked() {
	if m.inspector != nil {
		m.inspector.Close()
		m.inspector = nil
	}
}

func (m *Manager) ReleaseInspector(i *Inspector) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.inspector == i {
		m.endInspectorLocked()
	}
}

func (m *Manager) ownsLocked(viewID, login string) bool {
	v := m.views[viewID]
	return v != nil && m.owner == viewID && v.Login == login && m.child != nil
}

func (m *Manager) InspectorAllowed(viewID, login string, i *Inspector) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ownsLocked(viewID, login) && (i == nil || m.inspector == i)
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
