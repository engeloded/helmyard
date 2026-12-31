package browser

import "context"

type Clipboard struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

func (m *Manager) copySelection(ctx context.Context, session string) *Clipboard {
	result := &Clipboard{Kind: "clipboard"}
	var tree struct {
		FrameTree struct{ Frame struct{ ID string } }
	}
	if err := m.child.pipe.call(ctx, session, "Page.getFrameTree", nil, &tree); err != nil {
		return result
	}
	var world struct{ ExecutionContextID int }
	if err := m.child.pipe.call(ctx, session, "Page.createIsolatedWorld", map[string]string{
		"frameId": tree.FrameTree.Frame.ID, "worldName": "Helmyard selection",
	}, &world); err != nil {
		return result
	}
	const selection = `(() => {
		let doc = document;
		for (let depth=0; depth<8 && doc.activeElement?.contentDocument; depth++) doc=doc.activeElement.contentDocument;
		const field = doc.activeElement;
		if (field?.type === 'password') return '';
		if (typeof field?.selectionStart === 'number' && typeof field.value === 'string') {
			return field.value.slice(field.selectionStart,field.selectionEnd).slice(0,8000);
		}
		return (doc.getSelection()?.toString() ?? '').slice(0,8000);
	})()`
	var value struct{ Result struct{ Value string } }
	if err := m.child.pipe.call(ctx, session, "Runtime.evaluate", map[string]any{
		"contextId": world.ExecutionContextID, "expression": selection, "returnByValue": true,
	}, &value); err == nil {
		result.Text = value.Result.Value
	}
	return result
}
