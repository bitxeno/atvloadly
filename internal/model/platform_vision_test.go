package model

import "testing"

func TestInferVisionDeviceClass(t *testing.T) {
	cases := []struct {
		name, model, productType, want string
	}{
		{"Living Room", "", "", ""},
		{"Living Room Television", "", "", ""},
		{"AppleTV", "", "", ""},
		{"", "RealityDevice14,1", "", string(DeviceClassRealityDevice)},
		{"", "", "RealityDevice14,1", string(DeviceClassRealityDevice)},
		{"Gnan's Vision Pro", "", "", string(DeviceClassRealityDevice)},
		{"OfficeVision", "", "", ""},
		{"iPhone", "iPhone15,2", "", ""},
	}
	for _, c := range cases {
		got := InferVisionDeviceClass(c.name, c.model, c.productType)
		if got != c.want {
			t.Errorf("InferVisionDeviceClass(%q, %q, %q) = %q, want %q",
				c.name, c.model, c.productType, got, c.want)
		}
	}
}

func TestDeviceUsesMobileRefresh(t *testing.T) {
	cases := []struct {
		class string
		want  bool
	}{
		{string(DeviceClassiPhone), true},
		{string(DeviceClassiPad), true},
		{string(DeviceClassRealityDevice), true},
		{string(DeviceClassAppleTV), false},
	}
	for _, c := range cases {
		d := Device{DeviceClass: c.class}
		if got := d.UsesMobileRefresh(); got != c.want {
			t.Errorf("DeviceClass %q UsesMobileRefresh() = %v, want %v", c.class, got, c.want)
		}
	}
}

func TestParseDeviceClassVision(t *testing.T) {
	d := Device{Name: "Gnan's Vision Pro"}
	d.ParseDeviceClass()
	if d.DeviceClass != string(DeviceClassRealityDevice) {
		t.Errorf("ParseDeviceClass() = %q, want RealityDevice", d.DeviceClass)
	}

	d = Device{ProductType: "RealityDevice14,1"}
	d.ParseDeviceClass()
	if d.DeviceClass != string(DeviceClassRealityDevice) {
		t.Errorf("ParseDeviceClass() with ProductType = %q, want RealityDevice", d.DeviceClass)
	}
}

func TestProfilePlatformVision(t *testing.T) {
	if got := DeviceClassRealityDevice.ProfilePlatform(); got != ProfilePlatformXROS {
		t.Errorf("ProfilePlatform() = %q, want %q", got, ProfilePlatformXROS)
	}
}

func TestIsIPhoneAppIncludesVision(t *testing.T) {
	app := InstalledApp{DeviceClass: string(DeviceClassRealityDevice)}
	if !app.IsIPhoneApp() {
		t.Fatal("IsIPhoneApp() should be true for RealityDevice (mobile refresh path)")
	}
	if !app.IsVisionApp() {
		t.Fatal("IsVisionApp() should be true for RealityDevice")
	}
}

func TestRemoteDeviceGetDeviceClassVision(t *testing.T) {
	d := RemoteDevice{Model: "RealityDevice14,1"}
	if got := d.GetDeviceClass(); got != string(DeviceClassRealityDevice) {
		t.Errorf("GetDeviceClass() = %q, want RealityDevice", got)
	}
}
