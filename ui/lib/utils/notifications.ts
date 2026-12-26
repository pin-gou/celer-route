// Frontend defense-in-depth link whitelist for notification links. The server
// already rejects unsafe links; the UI refuses to navigate anywhere except a
// same-origin internal relative path (no protocol-relative URLs, no schemes,
// no query/fragment, no whitespace/backslashes).
export function safeInternalNotificationLink(link: string | null | undefined): string | null {
	const trimmed = (link ?? "").trim();
	if (!trimmed) return null;
	if (!trimmed.startsWith("/") || trimmed.startsWith("//")) return null;
	if (/[\s\r\n\\]/.test(trimmed)) return null;
	const lower = trimmed.toLowerCase();
	if (lower.includes("://") || lower.includes("javascript:") || lower.includes("data:") || lower.includes("vbscript:")) {
		return null;
	}
	if (/[?#]/.test(trimmed)) return null;
	return trimmed;
}