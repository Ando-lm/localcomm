package tray

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/prop"
)

const (
	// SNIPath is the object path of the StatusNotifierItem.
	SNIPath = dbus.ObjectPath("/StatusNotifierItem")
	// SNIInterface is the StatusNotifierItem interface name.
	SNIInterface = "org.kde.StatusNotifierItem"
	// MenuPath is the object path of the dbusmenu.
	MenuPath = dbus.ObjectPath("/MenuBar")
	// MenuInterface is the dbusmenu interface name.
	MenuInterface = "com.canonical.dbusmenu"

	watcherName = "org.kde.StatusNotifierWatcher"
	watcherPath = dbus.ObjectPath("/StatusNotifierWatcher")
)

type toolTip struct {
	IconPixmap []Pixmap
	IconName   string
	Title      string
	Subtitle   string
}

// Tray is a StatusNotifierItem: the cross desktop tray icon standard, used by
// KDE, GNOME (AppIndicator extension), XFCE, Cinnamon, Waybar and others.
type Tray struct {
	conn    *dbus.Conn
	log     *log.Logger
	props   *prop.Properties
	menu    *menuObject
	busName string

	// OnActivate is called when the user clicks the icon.
	OnActivate func()
}

type sniObject struct{ t *Tray }

func (o *sniObject) Activate(_, _ int32) *dbus.Error {
	if o.t.OnActivate != nil {
		go o.t.OnActivate()
	}
	return nil
}

func (o *sniObject) SecondaryActivate(_, _ int32) *dbus.Error { return nil }
func (o *sniObject) ContextMenu(_, _ int32) *dbus.Error       { return nil }
func (o *sniObject) Scroll(_ int32, _ string) *dbus.Error     { return nil }

// New connects to the session bus and prepares the tray item.
func New(logger *log.Logger) (*Tray, error) {
	if logger == nil {
		logger = log.Default()
	}
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("session bus: %w", err)
	}
	return &Tray{conn: conn, log: logger, menu: &menuObject{conn: conn}}, nil
}

// Export installs the DBus objects for the icon and its menu.
func (t *Tray) Export() error {
	pix := pixmaps("gray")
	tip := toolTip{IconPixmap: pix, Title: "Localcomm", Subtitle: "Avvio…"}

	sniProps := map[string]map[string]*prop.Prop{
		SNIInterface: {
			"Category":            {Value: "SystemServices"},
			"Id":                  {Value: "localcomm"},
			"Title":               {Value: "Localcomm", Writable: true},
			"Status":              {Value: "Active", Writable: true},
			"IconName":            {Value: ""},
			"IconPixmap":          {Value: pix, Writable: true},
			"OverlayIconName":     {Value: ""},
			"OverlayIconPixmap":   {Value: []Pixmap{}},
			"AttentionIconName":   {Value: ""},
			"AttentionIconPixmap": {Value: []Pixmap{}},
			"AttentionMovieName":  {Value: ""},
			"ToolTip":             {Value: tip, Writable: true},
			"ItemIsMenu":          {Value: false},
			"Menu":                {Value: MenuPath},
		},
	}
	ps, err := prop.Export(t.conn, SNIPath, sniProps)
	if err != nil {
		return err
	}
	t.props = ps

	menuProps := map[string]map[string]*prop.Prop{
		MenuInterface: {
			"Version":       {Value: uint32(3)},
			"TextDirection": {Value: "ltr"},
			"Status":        {Value: "normal"},
			"IconThemePath": {Value: []string{}},
		},
	}
	if _, err := prop.Export(t.conn, MenuPath, menuProps); err != nil {
		return err
	}

	if err := t.conn.Export(&sniObject{t}, SNIPath, SNIInterface); err != nil {
		return err
	}
	return t.conn.Export(t.menu, MenuPath, MenuInterface)
}

// SetState updates icon, tooltip and status.
// state is one of: gray, green, blue, error.
func (t *Tray) SetState(state, title, subtitle string) {
	if t.props == nil {
		return
	}
	pix := pixmaps(state)
	tip := toolTip{IconPixmap: pix, Title: title, Subtitle: subtitle}
	status := "Active"
	if state == "error" {
		// Passive items are hidden by some panels (Plasma); NeedsAttention
		// keeps the red cross visible and draws the user's attention.
		status = "NeedsAttention"
	}
	t.props.SetMust(SNIInterface, "IconPixmap", pix)
	t.props.SetMust(SNIInterface, "ToolTip", tip)
	t.props.SetMust(SNIInterface, "Status", status)
	t.props.SetMust(SNIInterface, "Title", title)

	t.conn.Emit(SNIPath, SNIInterface+".NewIcon")
	t.conn.Emit(SNIPath, SNIInterface+".NewToolTip")
	t.conn.Emit(SNIPath, SNIInterface+".NewStatus", status)
}

// SetMenu replaces the context menu.
func (t *Tray) SetMenu(items []*MenuItem) { t.menu.SetItems(items) }

// Register tells the desktop's StatusNotifierWatcher about this item.
func (t *Tray) Register() error {
	name, err := t.ensureName()
	if err != nil {
		return err
	}
	return t.conn.Object(watcherName, watcherPath).
		Call(watcherName+".RegisterStatusNotifierItem", 0, name).Err
}

func (t *Tray) ensureName() (string, error) {
	if t.busName != "" {
		return t.busName, nil
	}
	// The name is stable on purpose: desktop panels remember the visibility
	// choice (hidden/shown) per well known item name.
	name := "org.kde.StatusNotifierItem-localcomm"
	reply, err := t.conn.RequestName(name, dbus.NameFlagDoNotQueue)
	if err != nil {
		return "", err
	}
	if reply != dbus.RequestNameReplyPrimaryOwner && reply != dbus.RequestNameReplyAlreadyOwner {
		return "", fmt.Errorf("nome %s non disponibile (%v)", name, reply)
	}
	t.busName = name
	return name, nil
}

func (t *Tray) watcherAvailable() bool {
	var has bool
	err := t.conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, watcherName).Store(&has)
	return err == nil && has
}

// WaitForWatcher retries until a StatusNotifierWatcher is available. On GNOME
// this requires the AppIndicator extension; on desktops without any panel
// support the icon simply stays invisible.
func (t *Tray) WaitForWatcher(ctx context.Context) {
	hinted := false
	for {
		if t.watcherAvailable() {
			if err := t.Register(); err == nil {
				t.log.Printf("icona tray registrata")
				return
			} else {
				t.log.Printf("registrazione tray: %v", err)
			}
		} else if !hinted {
			t.log.Printf("nessun StatusNotifierWatcher: su GNOME installa gnome-shell-extension-appindicator")
			hinted = true
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

// WatchWatcher re-registers the item if the panel restarts.
func (t *Tray) WatchWatcher(ctx context.Context) {
	ch := make(chan *dbus.Signal, 16)
	t.conn.Signal(ch)
	defer t.conn.RemoveSignal(ch)

	if err := t.conn.AddMatchSignal(
		dbus.WithMatchObjectPath("/org/freedesktop/DBus"),
		dbus.WithMatchInterface("org.freedesktop.DBus"),
		dbus.WithMatchMember("NameOwnerChanged"),
	); err != nil {
		return
	}

	for {
		select {
		case <-ctx.Done():
			return
		case sig, ok := <-ch:
			if !ok {
				return
			}
			if len(sig.Body) < 3 {
				continue
			}
			name, _ := sig.Body[0].(string)
			owner, _ := sig.Body[2].(string)
			if name == watcherName && owner != "" {
				go func() {
					time.Sleep(2 * time.Second)
					if err := t.Register(); err == nil {
						t.log.Printf("icona tray ri-registrata")
					}
				}()
			}
		}
	}
}

// Close releases the bus connection.
func (t *Tray) Close() {
	if t.conn != nil {
		t.conn.Close()
	}
}
