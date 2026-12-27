//go:build windows

package windows

import (
	"errors"
	"math"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The few parts of the Core Audio COM API that audio.go needs, called through
// their vtables: Go has no COM bindings for it, and this needs no C compiler.
// The numbers passed to call are positions in each interface's vtable, as
// declared in mmdeviceapi.h, endpointvolume.h and propsys.h.

var (
	clsidMMDeviceEnumerator = windows.GUID{Data1: 0xBCDE0395, Data2: 0xE52F, Data3: 0x467C, Data4: [8]byte{0x8E, 0x3D, 0xC4, 0x57, 0x92, 0x91, 0x69, 0x2E}}
	iidMMDeviceEnumerator   = windows.GUID{Data1: 0xA95664D2, Data2: 0x9614, Data3: 0x4F35, Data4: [8]byte{0xA7, 0x46, 0xDE, 0x8D, 0xB6, 0x36, 0x17, 0xE6}}
	iidAudioEndpointVolume  = windows.GUID{Data1: 0x5CDF2C82, Data2: 0x841E, Data3: 0x4546, Data4: [8]byte{0x97, 0x22, 0x0C, 0xF7, 0x40, 0x78, 0x22, 0x9A}}

	// Undocumented, but unchanged since Windows 7 and what other volume tools
	// use: Windows has no public API for choosing the default output.
	clsidPolicyConfig = windows.GUID{Data1: 0x870AF99C, Data2: 0x171D, Data3: 0x4F9E, Data4: [8]byte{0xAF, 0x0D, 0xE6, 0x3D, 0xF4, 0x0C, 0x2B, 0xC9}}
	iidPolicyConfig   = windows.GUID{Data1: 0xF8679F50, Data2: 0x850A, Data3: 0x41CF, Data4: [8]byte{0x9C, 0x72, 0x43, 0x0F, 0x29, 0x02, 0x90, 0xC8}}

	pkeyDeviceFriendlyName = propertyKey{
		fmtid: windows.GUID{Data1: 0xA45C254E, Data2: 0xDF1C, Data3: 0x4EFD, Data4: [8]byte{0x80, 0x20, 0x67, 0xD1, 0x46, 0xA8, 0x50, 0xE0}},
		pid:   14,
	}

	ole32                = windows.NewLazySystemDLL("ole32.dll")
	procCoCreateInstance = ole32.NewProc("CoCreateInstance")
	procPropVariantClear = ole32.NewProc("PropVariantClear")
)

const (
	clsctxAll         = 0x17
	dataFlowRender    = 0 // eRender: outputs, not microphones
	deviceStateActive = 1
	stgmRead          = 0
	vtLPWSTR          = 31

	// ERole: Windows keeps a default output for each.
	roleConsole        = 0
	roleMultimedia     = 1
	roleCommunications = 2

	errNotFound = syscall.Errno(0x80070490) // E_NOTFOUND: there is no such device
)

type propertyKey struct {
	fmtid windows.GUID
	pid   uint32
}

// propVariant is a PROPVARIANT holding a string.
type propVariant struct {
	vt  uint16
	_   [3]uint16
	str *uint16
	_   uintptr
}

// comObject is any COM interface pointer.
type comObject struct{ vtable *[32]uintptr }

// call runs the interface's method at this vtable position. A pointer
// argument must be converted to uintptr in the call itself: uintptrescapes
// then keeps what it points to alive and in place until the method returns.
//
//go:uintptrescapes
func (o *comObject) call(method int, args ...uintptr) error {
	all := append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)
	result, _, _ := syscall.SyscallN(o.vtable[method], all...)
	return hresult(result)
}

func (o *comObject) release() { _ = o.call(2) }

// hresult is the error in an HRESULT, or nil: failures have the top bit set.
func hresult(result uintptr) error {
	if int32(result) < 0 {
		return syscall.Errno(uint32(result))
	}
	return nil
}

// withCOM runs fn with COM ready to use on its thread. COM is set up per
// thread, so the goroutine must not move to another one meanwhile.
func withCOM(fn func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED)
	// S_FALSE means this thread already had COM set up; that counts too, and
	// has to be undone the same way.
	if err != nil && err != syscall.Errno(windows.S_FALSE) {
		return err
	}
	defer windows.CoUninitialize()
	return fn()
}

func createInstance(class, iid *windows.GUID) (*comObject, error) {
	var object *comObject
	result, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(class)), 0, clsctxAll,
		uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&object)))
	return object, hresult(result)
}

// ---- IMMDeviceEnumerator, IMMDeviceCollection -------------------------------

type deviceEnumerator struct{ *comObject }

func newDeviceEnumerator() (deviceEnumerator, error) {
	object, err := createInstance(&clsidMMDeviceEnumerator, &iidMMDeviceEnumerator)
	return deviceEnumerator{object}, err
}

// outputs calls fn with every output that is plugged in and enabled, until fn
// returns false or fails. The device is only valid during the call.
func (e deviceEnumerator) outputs(fn func(audioDevice) (bool, error)) error {
	var collection *comObject
	if err := e.call(3, dataFlowRender, deviceStateActive, uintptr(unsafe.Pointer(&collection))); err != nil {
		return err
	}
	defer collection.release()

	var count uint32
	if err := collection.call(3, uintptr(unsafe.Pointer(&count))); err != nil {
		return err
	}
	for i := range count {
		var device *comObject
		if err := collection.call(4, uintptr(i), uintptr(unsafe.Pointer(&device))); err != nil {
			return err
		}
		more, err := fn(audioDevice{device})
		device.release()
		if err != nil || !more {
			return err
		}
	}
	return nil
}

// defaultOutput is the output programs play through unless told otherwise.
// The error is errNotFound when the computer has no output at all.
func (e deviceEnumerator) defaultOutput() (audioDevice, error) {
	var device *comObject
	err := e.call(4, dataFlowRender, roleMultimedia, uintptr(unsafe.Pointer(&device)))
	return audioDevice{device}, err
}

// ---- IMMDevice, IPropertyStore ----------------------------------------------

type audioDevice struct{ *comObject }

// id identifies the device across restarts and replugging.
func (d audioDevice) id() (string, error) {
	var id *uint16
	if err := d.call(5, uintptr(unsafe.Pointer(&id))); err != nil {
		return "", err
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(id))
	return windows.UTF16PtrToString(id), nil
}

// friendlyName is the name Windows shows, such as "Speakers (Realtek Audio)".
func (d audioDevice) friendlyName() (string, error) {
	var store *comObject
	if err := d.call(4, stgmRead, uintptr(unsafe.Pointer(&store))); err != nil {
		return "", err
	}
	defer store.release()

	var value propVariant
	if err := store.call(5, uintptr(unsafe.Pointer(&pkeyDeviceFriendlyName)), uintptr(unsafe.Pointer(&value))); err != nil {
		return "", err
	}
	defer func() { _, _, _ = procPropVariantClear.Call(uintptr(unsafe.Pointer(&value))) }()
	if value.vt != vtLPWSTR {
		return "", nil
	}
	return windows.UTF16PtrToString(value.str), nil
}

func (d audioDevice) endpointVolume() (endpointVolume, error) {
	var object *comObject
	err := d.call(3, uintptr(unsafe.Pointer(&iidAudioEndpointVolume)), clsctxAll, 0, uintptr(unsafe.Pointer(&object)))
	return endpointVolume{object}, err
}

// ---- IAudioEndpointVolume ---------------------------------------------------

// endpointVolume is one device's volume, on the 0.0-1.0 scale of the Windows
// volume slider.
type endpointVolume struct{ *comObject }

func (v endpointVolume) level() (float32, error) {
	var level float32
	err := v.call(9, uintptr(unsafe.Pointer(&level)))
	return level, err
}

// setLevel passes a float as an integer: on amd64 Go copies the first four
// arguments into the floating-point registers too, where Windows looks. On
// arm64 it doesn't, and Windows would set whatever volume it found there.
func (v endpointVolume) setLevel(level float32) error {
	if runtime.GOARCH == "arm64" {
		return errors.New("setting the volume needs the amd64 build of quavad")
	}
	return v.call(7, uintptr(math.Float32bits(level)), 0)
}

func (v endpointVolume) muted() (bool, error) {
	var muted int32
	err := v.call(15, uintptr(unsafe.Pointer(&muted)))
	return muted != 0, err
}

func (v endpointVolume) setMuted(muted bool) error {
	var value uintptr
	if muted {
		value = 1
	}
	return v.call(14, value, 0)
}

// ---- IPolicyConfig ----------------------------------------------------------

// setDefaultOutput makes a device the default for every kind of sound, like
// choosing it in the taskbar's volume menu.
func setDefaultOutput(id string) error {
	name, err := windows.UTF16PtrFromString(id)
	if err != nil {
		return err
	}
	policy, err := createInstance(&clsidPolicyConfig, &iidPolicyConfig)
	if err != nil {
		return err
	}
	defer policy.release()

	for _, role := range []uintptr{roleConsole, roleMultimedia, roleCommunications} {
		if err := policy.call(13, uintptr(unsafe.Pointer(name)), role); err != nil {
			return err
		}
	}
	return nil
}
