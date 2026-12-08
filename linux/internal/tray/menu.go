package tray

import (
	"sync"

	"github.com/godbus/dbus/v5"
)

// MenuItem is one entry of the tray context menu.
type MenuItem struct {
	ID        int32
	Label     string
	Enabled   bool
	Visible   bool
	Separator bool
	OnClick   func()
}

type dbusMenuItem struct {
	ID       int32
	Props    map[string]dbus.Variant
	Children []dbus.Variant
}

type groupProps struct {
	ID    int32
	Props map[string]dbus.Variant
}

// menuObject implements com.canonical.dbusmenu, the menu protocol used by
// StatusNotifierItem. It is intentionally small: labels, enable state,
// separators and click callbacks.
type menuObject struct {
	conn     *dbus.Conn
	mu       sync.Mutex
	items    []*MenuItem
	revision uint32
}

// SetItems replaces the menu model and notifies the panel.
func (m *menuObject) SetItems(items []*MenuItem) {
	m.mu.Lock()
	m.items = items
	m.revision++
	revision := m.revision
	m.mu.Unlock()
	m.conn.Emit(MenuPath, "com.canonical.dbusmenu.LayoutUpdated", revision, int32(0))
}

func (m *menuObject) GetLayout(parentID int32, _ int32, _ []string) (uint32, []dbusMenuItem, *dbus.Error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	root := m.buildLocked(parentID)
	if root == nil {
		return m.revision, []dbusMenuItem{}, nil
	}
	return m.revision, []dbusMenuItem{*root}, nil
}

func (m *menuObject) GetGroupProperties(ids []int32, _ []string) ([]groupProps, *dbus.Error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []groupProps
	if len(ids) == 0 {
		for _, it := range m.items {
			out = append(out, groupProps{ID: it.ID, Props: propsFor(it)})
		}
		return out, nil
	}
	for _, id := range ids {
		if it := m.findLocked(id); it != nil {
			out = append(out, groupProps{ID: it.ID, Props: propsFor(it)})
		}
	}
	return out, nil
}

func (m *menuObject) GetProperty(id int32, name string) (dbus.Variant, *dbus.Error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	it := m.findLocked(id)
	if it == nil {
		return dbus.Variant{}, dbus.NewError("org.freedesktop.DBus.Error.InvalidArgs", []interface{}{"id sconosciuto"})
	}
	if v, ok := propsFor(it)[name]; ok {
		return v, nil
	}
	return dbus.Variant{}, dbus.NewError("org.freedesktop.DBus.Error.InvalidArgs", []interface{}{"proprietà sconosciuta"})
}

func (m *menuObject) Event(id int32, eventID string, _ dbus.Variant, _ uint32) *dbus.Error {
	if eventID != "clicked" {
		return nil
	}
	m.mu.Lock()
	it := m.findLocked(id)
	var handler func()
	if it != nil {
		handler = it.OnClick
	}
	m.mu.Unlock()
	if handler != nil {
		go handler()
	}
	return nil
}

func (m *menuObject) AboutToShow(_ int32) (bool, *dbus.Error) { return false, nil }

func (m *menuObject) AboutToShowGroup(ids []int32) ([]int32, []int32, *dbus.Error) {
	return []int32{}, []int32{}, nil
}

func (m *menuObject) buildLocked(parent int32) *dbusMenuItem {
	if parent == 0 {
		root := &dbusMenuItem{
			ID: 0,
			Props: map[string]dbus.Variant{
				"children-display": dbus.MakeVariant("submenu"),
			},
			Children: []dbus.Variant{},
		}
		for _, it := range m.items {
			child := buildItem(it)
			root.Children = append(root.Children, dbus.MakeVariant(child))
		}
		return root
	}
	if it := m.findLocked(parent); it != nil {
		item := buildItem(it)
		return &item
	}
	return nil
}

func (m *menuObject) findLocked(id int32) *MenuItem {
	for _, it := range m.items {
		if it.ID == id {
			return it
		}
	}
	return nil
}

func buildItem(it *MenuItem) dbusMenuItem {
	return dbusMenuItem{ID: it.ID, Props: propsFor(it), Children: []dbus.Variant{}}
}

func propsFor(it *MenuItem) map[string]dbus.Variant {
	p := map[string]dbus.Variant{
		"visible": dbus.MakeVariant(it.Visible),
		"enabled": dbus.MakeVariant(it.Enabled),
	}
	if it.Separator {
		p["type"] = dbus.MakeVariant("separator")
		return p
	}
	p["type"] = dbus.MakeVariant("standard")
	p["label"] = dbus.MakeVariant(it.Label)
	return p
}
