package pathsel

import (
	"errors"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

type fakeNetworkAPI struct {
	context     unsafe.Pointer
	registerErr error
	cancelCalls int
}

func (api *fakeNetworkAPI) register(context unsafe.Pointer, handle *windows.Handle) error {
	api.context = context
	*handle = windows.Handle(123)
	return api.registerErr
}

func (api *fakeNetworkAPI) cancel(handle windows.Handle) error {
	api.cancelCalls++
	if handle != windows.Handle(123) {
		return errors.New("wrong notification handle")
	}
	return nil
}

func TestWindowsNetworkSourceUsesFakeAPI(t *testing.T) {
	api := &fakeNetworkAPI{}
	source, err := newNetworkChangeSource(api)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { source.Close() })
	for range 3 {
		interfaceChanged(api.context, 0, 0)
	}
	if len(source.Changes()) != 1 {
		t.Fatal("interface changes were not coalesced")
	}
	<-source.Changes()
	interfaceChanged(api.context, 0, 0)
	if len(source.Changes()) != 1 {
		t.Fatal("second interface change was not delivered")
	}
	if err := source.Close(); err != nil {
		t.Fatal(err)
	}
	if err := source.Close(); err != nil || api.cancelCalls != 1 {
		t.Fatalf("repeated Close = %v, cancel calls = %d", err, api.cancelCalls)
	}
	if _, found := networkSources.Load(api.context); found {
		t.Fatal("closed source retained callback context")
	}
	interfaceChanged(api.context, 0, 0)
	<-source.Changes()
	if _, open := <-source.Changes(); open {
		t.Fatal("changes channel stayed open after cancellation")
	}
}

func TestWindowsNetworkSourceRegistrationFailure(t *testing.T) {
	want := errors.New("fake registration failure")
	api := &fakeNetworkAPI{registerErr: want}
	if _, err := newNetworkChangeSource(api); !errors.Is(err, want) {
		t.Fatalf("registration failure = %v", err)
	}
	if _, found := networkSources.Load(api.context); found || api.cancelCalls != 0 {
		t.Fatal("failed registration retained callback or canceled invalid handle")
	}
}
