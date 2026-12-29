package model

import (
	"strings"
	"time"
)

type Device struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ServiceName string `json:"service_name"`
	IP          string `json:"ip"`
	Port        uint16 `json:"port,omitempty"`
	MacAddr     string `json:"mac_addr"`
	UDID        string `json:"udid"`
	// Manual marks a device the user entered by IP (not discovered via mDNS).
	// Its Port is resolved by pairing-port discovery before pairing.
	Manual                   bool             `json:"manual,omitempty"`
	Connection               DeviceConnection `json:"connection"`
	Status                   DeviceStatus     `json:"status"`
	Enable                   bool             `json:"enable"`
	Message                  string           `json:"message"`
	DeviceClass              string           `json:"device_class"`
	ProductType              string           `json:"product_type"`
	ProductVersion           string           `json:"product_version"`
	DeveloperModeStatus      bool             `json:"developer_mode_status"`
	PersonalizedImageMounted bool             `json:"personalized_image_mounted"`
	DiscoveryAt              time.Time        `json:"-"`
	// PortResolvedAt is when a manual device's dynamic tunnel Port was last
	// discovered. Not serialized: it only guards the in-memory cache.
	PortResolvedAt time.Time `json:"-"`
}

func (d *Device) ParseDeviceClass() {
	if d.DeviceClass == "" {
		if vision := InferVisionDeviceClass(d.Name, "", d.ProductType); vision != "" {
			d.DeviceClass = vision
		} else if strings.HasSuffix(d.Name, "AppleTV") {
			d.DeviceClass = string(DeviceClassAppleTV)
		} else if strings.HasSuffix(d.Name, "iPad") {
			d.DeviceClass = string(DeviceClassiPad)
		} else if strings.HasSuffix(d.Name, "iPhone") {
			d.DeviceClass = string(DeviceClassiPhone)
		} else {
			d.DeviceClass = string(DeviceClassAppleTV)
		}
	}
}

func (d *Device) IsIPhone() bool {
	return d.DeviceClass == string(DeviceClassiPhone) || d.DeviceClass == string(DeviceClassiPad)
}

const (
	Unpaired DeviceStatus = "unpaired"
	Paired   DeviceStatus = "paired"
	Pairable DeviceStatus = "pairable"

	DeviceClassiPhone  DeviceClass = "iPhone"
	DeviceClassiPad    DeviceClass = "iPad"
	DeviceClassAppleTV DeviceClass = "AppleTV"

	DeviceConnectionLockdown DeviceConnection = "Lockdown"
	DeviceConnectionRemote   DeviceConnection = "RPPairing"
)

type DeviceStatus string
type DeviceClass string
type DeviceConnection string

// ProfilePlatform returns the provisioning profile platform ("iOS", "tvOS", "xrOS")
// required to install apps on the device class, or "" when unknown.
func (c DeviceClass) ProfilePlatform() string {
	switch c {
	case DeviceClassAppleTV:
		return "tvOS"
	case DeviceClassiPhone, DeviceClassiPad:
		return "iOS"
	case DeviceClassRealityDevice:
		return ProfilePlatformXROS
	default:
		return ""
	}
}
