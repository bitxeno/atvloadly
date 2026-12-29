// Helpers for Apple device_class values returned by the API.

export function deviceClassOf(item) {
  return ((item && item.device_class) || "").toLowerCase();
}

export function isIPhone(item) {
  const cls = deviceClassOf(item);
  if (cls) {
    return cls === "iphone" || cls === "ipad";
  }
  const name = ((item && item.name) || "").toLowerCase();
  return name.includes("iphone") || name.includes("ipad");
}

export function isVision(item) {
  const cls = deviceClassOf(item);
  if (cls) {
    return cls === "realitydevice";
  }
  const name = ((item && item.name) || "").toLowerCase();
  return (
    name.includes("vision pro") ||
    name.includes("visionpro") ||
    name.includes("apple vision") ||
    name.endsWith("vision")
  );
}

export function isAppleTV(item) {
  // Empty class stays with Apple TV discovery (upstream default) unless the
  // name already looks like an iPhone/iPad or Vision Pro.
  if (isIPhone(item) || isVision(item)) {
    return false;
  }
  const cls = deviceClassOf(item);
  if (cls) {
    return cls === "appletv";
  }
  return true;
}

// True for devices that use the RPPairing / pairing-file add-device flow.
export function isMobilePairingDevice(item) {
  return isIPhone(item) || isVision(item);
}
