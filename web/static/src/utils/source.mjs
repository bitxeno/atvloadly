// Helpers for apps tracked against a GitHub repository or an AltStore source.

const ownerRepoPattern = /^[A-Za-z0-9][A-Za-z0-9-]*\/[A-Za-z0-9._-]+\/?$/;
const githubHosts = new Set(["github.com", "www.github.com"]);

// guessSourceKind returns "github" for a GitHub repository (owner/repo or a
// github.com URL), "altstore" for any other http(s) URL, and "" otherwise.
// Direct IPA links are not sources and return "".
export function guessSourceKind(url) {
  const value = String(url ?? "").trim();
  if (ownerRepoPattern.test(value)) {
    return "github";
  }

  let parsed;
  try {
    parsed = new URL(/^[a-z][a-z0-9+.-]*:\/\//i.test(value) ? value : `https://${value}`);
  } catch {
    return "";
  }
  if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
    return "";
  }

  const path = parsed.pathname.toLowerCase();
  if (path.endsWith(".ipa") || path.endsWith(".tipa")) {
    return "";
  }
  if (githubHosts.has(parsed.hostname.toLowerCase()) && !path.endsWith(".json")) {
    return parsed.pathname.split("/").filter(Boolean).length >= 2 ? "github" : "";
  }
  // Without a scheme only owner/repo and github.com locations are recognized.
  return /^https?:\/\//i.test(value) ? "altstore" : "";
}

const byteUnits = ["KB", "MB", "GB"];

// formatBytes renders a size with decimal units, e.g. 52100000 -> "52.1 MB".
export function formatBytes(n) {
  let value = Number(n);
  if (!Number.isFinite(value) || value <= 0) {
    return "";
  }
  if (value < 1000) {
    return `${value} B`;
  }
  let unit = "";
  for (const u of byteUnits) {
    value /= 1000;
    unit = u;
    if (value < 1000) {
      break;
    }
  }
  return `${value >= 100 ? value.toFixed(0) : value.toFixed(1)} ${unit}`;
}

const platformLabels = { tvos: "tvOS", ios: "iOS", visionos: "visionOS" };

// platformLabel returns the display name of a build platform hint.
export function platformLabel(platform) {
  return platformLabels[platform] || "";
}

const devicePlatforms = { AppleTV: "tvos", iPhone: "ios", iPad: "ios", RealityDevice: "visionos" };

// devicePlatform mirrors the server: the platform of a device class, or "".
export function devicePlatform(deviceClass) {
  return devicePlatforms[deviceClass] || "";
}

// catalogBuilds flattens the saved sources of the catalog into one build list
// where each build records its source_url and source_name. Builds for the
// platform of deviceClass come first, then builds of unknown platform, then
// builds for the other platform, each group in catalog order.
export function catalogBuilds(catalog, deviceClass) {
  const want = devicePlatform(deviceClass);
  const rank = (build) => (!want || build.platform === want ? 0 : build.platform ? 2 : 1);
  return catalog
    .flatMap((source) =>
      (source.builds || []).map((build) => ({ ...build, source_url: source.url, source_name: source.name }))
    )
    .sort((a, b) => rank(a) - rank(b));
}

const searchFields = ["name", "bundle_id", "developer", "subtitle", "version", "source_name"];

// searchBuilds returns the builds matching every whitespace-separated term of
// query, case-insensitively: each term must appear in one of the build name,
// bundle identifier, developer, subtitle, version or source name. An empty
// query returns all builds.
export function searchBuilds(builds, query) {
  const terms = String(query ?? "").toLowerCase().split(/\s+/).filter(Boolean);
  if (terms.length === 0) {
    return builds;
  }
  return builds.filter((build) => {
    const texts = searchFields.map((field) => String(build[field] ?? "").toLowerCase());
    return terms.every((term) => texts.some((text) => text.includes(term)));
  });
}

// listedBuilds returns the first max builds. The build matching pinned is
// listed first when it comes later, so a build selected beyond the cap is
// still shown.
export function listedBuilds(builds, max, pinned) {
  const shown = builds.slice(0, max);
  const later = builds.slice(max).find(pinned);
  return later ? [later, ...shown] : shown;
}

// filterMatches mirrors the server check that a tracking filter selects a
// build: a case-insensitive asset name regexp for GitHub, the bundle
// identifier for AltStore. Filters JavaScript cannot compile do not match.
export function filterMatches(kind, filter, build) {
  if (!filter || !build) {
    return false;
  }
  if (kind === "altstore") {
    return filter === build.bundle_id;
  }
  const insensitive = filter.startsWith("(?i)");
  try {
    return new RegExp(insensitive ? filter.slice(4) : filter, insensitive ? "i" : "").test(build.name);
  } catch {
    return false;
  }
}

// installLinkFilter returns the filter to save before the source dialog
// installs selection on an app linked to source, or null when the link needs
// no change. A new filter for the same source is only saved by the update
// once it installs, so a failed switch to another variant (maybe another app)
// keeps tracking the installed one.
export function installLinkFilter(source, selection, autoUpdate) {
  const sameSource =
    !!source.kind && selection.kind === source.kind && selection.url.toLowerCase() === source.url.toLowerCase();
  if (!sameSource) {
    return selection.filter;
  }
  if (selection.prerelease !== source.prerelease || autoUpdate !== source.auto_update) {
    return source.filter;
  }
  return null;
}

// updateFailed reports whether installing the latest build of source failed.
// Such a build is not installed automatically again.
export function updateFailed(source) {
  return !!source?.failed_build_id && source.failed_build_id === source.latest_build_id;
}
