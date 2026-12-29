package model

import "strings"

const (
	// DeviceClassRealityDevice is the lockdown DeviceClass for Apple Vision Pro.
	DeviceClassRealityDevice DeviceClass = "RealityDevice"

	// ProfilePlatformXROS is the provisioning-profile platform for visionOS.
	ProfilePlatformXROS = "xrOS"
	// IPAPlatformXROS is the CFBundleSupportedPlatforms value for visionOS IPAs.
	IPAPlatformXROS = "XROS"
)

// IsVision reports whether the device is an Apple Vision Pro (RealityDevice).
func (d *Device) IsVision() bool {
	return d.DeviceClass == string(DeviceClassRealityDevice)
}

// UsesMobileRefresh reports whether the device refreshes like iPhone/iPad:
// when discovered unlocked on Wi-Fi, not on the overnight Apple TV cron.
func (d *Device) UsesMobileRefresh() bool {
	return d.IsIPhone() || d.IsVision()
}

// IsVisionApp reports whether the installed app targets a Vision Pro.
func (t InstalledApp) IsVisionApp() bool {
	return t.DeviceClass == string(DeviceClassRealityDevice)
}

// InferVisionDeviceClass returns RealityDevice when name, model, or product
// type looks like a Vision Pro, or "" when it does not.
func InferVisionDeviceClass(name, model, productType string) string {
	for _, s := range []string{name, model, productType} {
		lower := strings.ToLower(s)
		if strings.Contains(lower, "realitydevice") ||
			strings.Contains(lower, "vision pro") ||
			strings.Contains(lower, "visionpro") ||
			strings.Contains(lower, "apple vision") ||
			strings.HasSuffix(lower, "vision") {
			return string(DeviceClassRealityDevice)
		}
	}
	return ""
}
