package tun

import (
	"context"
	"net"
	"sync"
	"sync/atomic"

	"github.com/google/uuid"
	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/transport/internet"
)

type InterfaceUpdater struct {
	sync.Mutex

	tunIndex  int
	fixedName string
	iface     *net.Interface
}

var activeUpdater atomic.Pointer[InterfaceUpdater]

func currentUpdater() *InterfaceUpdater {
	return activeUpdater.Load()
}

func setUpdater(u *InterfaceUpdater) {
	activeUpdater.Store(u)
}

func clearUpdater(u *InterfaceUpdater) {
	if u != nil {
		activeUpdater.CompareAndSwap(u, nil)
	}
}

func (u *InterfaceUpdater) Get() *net.Interface {
	u.Lock()
	defer u.Unlock()

	return u.iface
}

func (u *InterfaceUpdater) Update() {
	u.Lock()
	defer u.Unlock()

	got, err := findOutboundInterface(u.tunIndex, u.fixedName)
	if err != nil {
		errors.LogInfoInner(context.Background(), err, "[tun] failed to update interface")
		if u.iface != nil {
			internet.BumpDialerInterfaceGeneration()
			u.iface = nil
			internet.BumpDialerInterfaceGeneration()
		}
		return
	}

	if got == nil {
		errors.LogInfo(context.Background(), "[tun] failed to update interface > got == nil")
		if u.iface != nil {
			internet.BumpDialerInterfaceGeneration()
			u.iface = nil
			internet.BumpDialerInterfaceGeneration()
		}
		return
	}

	if u.iface != nil && u.iface.Index == got.Index && u.iface.Name == got.Name {
		return
	}

	// Bracket the interface change with generation bumps so dials racing the switch
	// always observe preDialGen != postDialGen and never join a mismatched UDP mapping.
	internet.BumpDialerInterfaceGeneration()
	u.iface = got
	internet.BumpDialerInterfaceGeneration()
	errors.LogInfo(context.Background(), "[tun] update interface ", got.Name, " ", got.Index)
}

// ParseGUID parses a canonical textual GUID, as in
// "00000000-0000-0000-0000-000000000000", into the 16 bytes it denotes.
// The form is all that is accepted, not the other ones uuid.Parse takes,
// such as one without hyphens; the length check is what rules those out.
func ParseGUID(s string) ([16]byte, error) {
	if len(s) != 36 {
		return [16]byte{}, errors.New("invalid guid: ", s, ", want xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx")
	}
	id, err := uuid.Parse(s)
	if err != nil {
		return [16]byte{}, errors.New("invalid guid: ", s, ", want xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx").Base(err)
	}
	return id, nil
}
