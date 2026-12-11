package pathsel

import (
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

type networkAPI interface {
	register(unsafe.Pointer, *windows.Handle) error
	cancel(windows.Handle) error
}

type windowsNetworkAPI struct{}

var (
	networkSources          sync.Map
	interfaceChangeCallback = windows.NewCallback(interfaceChanged)
)

func interfaceChanged(context unsafe.Pointer, row, notification uintptr) uintptr {
	if source, found := networkSources.Load(context); found {
		source.(*networkSource).notify()
	}
	return 0
}

func NewNetworkChangeSource() (NetworkChangeSource, error) {
	return newNetworkChangeSource(windowsNetworkAPI{})
}

func newNetworkChangeSource(api networkAPI) (NetworkChangeSource, error) {
	source := &networkSource{changes: make(chan struct{}, 1)}
	// Keep the opaque caller context alive until all callbacks are canceled.
	context := unsafe.Pointer(new(byte))
	networkSources.Store(context, source)
	var handle windows.Handle
	if err := api.register(context, &handle); err != nil {
		networkSources.Delete(context)
		return nil, err
	}
	source.cancel = func() error {
		if err := api.cancel(handle); err != nil {
			return err
		}
		networkSources.Delete(context)
		return nil
	}
	return source, nil
}

func (windowsNetworkAPI) register(context unsafe.Pointer, handle *windows.Handle) error {
	return windows.NotifyIpInterfaceChange(windows.AF_UNSPEC, interfaceChangeCallback, context, false, handle)
}

func (windowsNetworkAPI) cancel(handle windows.Handle) error {
	return windows.CancelMibChangeNotify2(handle)
}
