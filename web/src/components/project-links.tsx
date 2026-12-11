export const REPO_URL = "https://github.com/bangzi-dev/bangzi";
export const ISSUES_URL = "https://github.com/bangzi-dev/bangzi/issues";
export const RELEASES_URL = "https://github.com/bangzi-dev/bangzi/releases";

/**
 * The release page for one tag ("v0.0.3"), or "" when there is no tag: a
 * source build's version names no release, and linking it at the releases
 * index would send the reader somewhere that is not the build they run.
 */
export function releaseUrl(tag: string | undefined): string {
  return tag ? `${REPO_URL}/releases/tag/${encodeURIComponent(tag)}` : "";
}

/**
 * The commit page for a build's commit, or "" when the value is not a hex
 * SHA (7–40 characters, the range GitHub accepts). Anything else cannot
 * name a commit there, so the badge shows it as plain text, not a 404 link.
 */
export function commitUrl(commit: string | undefined): string {
  return commit && /^[0-9a-f]{7,40}$/i.test(commit) ? `${REPO_URL}/commit/${commit}` : "";
}

// Where the project lives: source, bug reports, releases. Settings → About
// lists all three, and the sign-in copyright line links the name back to the
// repository. Links open in a new tab: leaving the console to file an issue
// should not throw away whatever was on screen.
