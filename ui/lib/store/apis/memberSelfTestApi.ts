import { getApiBaseUrl } from "@/lib/utils/port";

// Member key self-test helper (P3 / D7). Uses plain fetch so the one-time
// temp token never enters Redux state, localStorage, logs or the DOM. The
// token is held in a local variable for the duration of the two requests and
// discarded immediately after the probe completes.

export interface MemberSelfTestTokenResponse {
	token: string;
	expires_at: string;
	ttl_seconds: number;
	scope: string;
	virtual_key_id: string;
	header: string;
	endpoint: string;
}

export interface MemberSelfTestError {
	status_code: number;
	category: string;
	message: string;
}

export interface MemberSelfTestResult {
	ok: boolean;
	status: string;
	status_code: number;
	model: string;
	provider?: string;
	latency_ms: number;
	request_id?: string;
	error?: MemberSelfTestError;
}

async function parseApiError(res: Response): Promise<string> {
	try {
		const data = (await res.json()) as { error?: { message?: string }; message?: string };
		if (data?.error?.message) return data.error.message;
		if (data?.message) return data.message;
	} catch {
		// ignore non-JSON error body
	}
	return `HTTP ${res.status}`;
}

export async function issueMemberSelfTestToken(vkID: string): Promise<MemberSelfTestTokenResponse> {
	const res = await fetch(`${getApiBaseUrl()}/member/virtual-keys/${encodeURIComponent(vkID)}/self-test-token`, {
		method: "POST",
		credentials: "include",
	});
	if (!res.ok) {
		throw new Error(await parseApiError(res));
	}
	return (await res.json()) as MemberSelfTestTokenResponse;
}

export async function executeMemberSelfTest(vkID: string, model: string, token: string): Promise<MemberSelfTestResult> {
	const res = await fetch(`${getApiBaseUrl()}/member/self-test/${encodeURIComponent(vkID)}`, {
		method: "POST",
		credentials: "include",
		headers: {
			"Content-Type": "application/json",
			"X-Bifrost-Temp-Token": token,
		},
		body: JSON.stringify({ model }),
	});
	if (!res.ok) {
		throw new Error(await parseApiError(res));
	}
	return (await res.json()) as MemberSelfTestResult;
}