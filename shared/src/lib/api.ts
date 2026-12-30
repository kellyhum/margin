import type {
    Device,
    EventType,
    Link,
    ReadEvent,
    RecoveryEmail,
} from "./types";
import { clearToken, getToken } from "./token";

// the website leaves VITE_API_URL unset, so calls stay "/api/..." and go through the Vite proxy.
// the extension has no proxy, so it sets the server's full address in .env.local
const apiUrl = import.meta.env.VITE_API_URL ?? "";

export type SaveResult = "saved" | "unreadable" | "duplicate";

// lastDevice = the server won't remove your only device, since nobody could open the library again
export type RemoveResult = "removed" | "lastDevice";

// needsApproval = nothing was saved, another device has to approve it first
export type AddRecoveryEmailResult = "saved" | "needsApproval";

type AddRecoveryEmailResponse = {
    needsApproval: boolean;
};

type LookupResponse = {
    exists: boolean;
    link: Link | null;
};

type NewDeviceResponse = {
    token: string;
};

export type AuthCodeResponse = {
    authCode: string;
    expiresAt: string; // when the code stops working (the server's time)
};

export type DevicesResponse = {
    currentDeviceId: string; // the device making the request (this one)
    devices: Device[];
};

// fetch with this device's token attached
async function authedFetch(path: string, init: RequestInit = {}) {
    const token = await getToken();
    // don't send it at all: the 401 would clear the token and redirect to /welcome, even from /welcome
    if (token === null) {
        throw new Error("this device has no token yet");
    }

    const headers = new Headers(init.headers);
    headers.set("Authorization", `Bearer ${token}`);
    const res = await fetch(`${apiUrl}${path}`, { ...init, headers: headers });

    // the token expired or was revoked, so it's no use anymore
    if (res.status === 401) {
        await clearToken();
    }

    return res;
}

export async function createDevice(name: string): Promise<string> {
    const res = await fetch(`${apiUrl}/api/devices`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name: name }),
    });

    // 429 = the server limits how many new devices can start at once
    if (res.status === 429) {
        throw new Error("too many new devices right now, wait a minute");
    }
    if (!res.ok) {
        throw new Error(`POST /api/devices failed with ${res.status}`);
    }

    const body: NewDeviceResponse = await res.json();
    return body.token;
}

// a one-time code that another device types in to join this device's library
export async function createAuthCode(): Promise<AuthCodeResponse> {
    const res = await authedFetch("/api/auth-codes", { method: "POST" });
    if (!res.ok) {
        throw new Error(`POST /api/auth-codes failed with ${res.status}`);
    }

    return res.json();
}

// joins the library the code belongs to and returns this device's new token.
// plain fetch like createDevice: this device has no token yet, and a 401 here means a bad code, not a bad token
export async function pairDevice(code: string, name: string): Promise<string> {
    const res = await fetch(`${apiUrl}/api/devices/pair`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ code: code, name: name }),
    });

    // 401 = wrong, expired, or already used. the server doesn't say which on purpose
    if (res.status === 401) {
        throw new Error("wrong or expired code");
    }

    // 429 = the server limits how fast codes can be tried
    if (res.status === 429) {
        throw new Error("too many tries, wait a minute");
    }
    if (!res.ok) {
        throw new Error(`POST /api/devices/pair failed with ${res.status}`);
    }

    const body: NewDeviceResponse = await res.json();
    return body.token;
}

// every device on this library that can still log in, and which one is this device
export async function fetchDevices(): Promise<DevicesResponse> {
    const res = await authedFetch("/api/devices");
    if (!res.ok) {
        throw new Error(`GET /api/devices failed with ${res.status}`);
    }

    return res.json();
}

// removing your own device = signing out
export async function removeDevice(id: string): Promise<RemoveResult> {
    const res = await authedFetch(`/api/devices/${id}`, { method: "DELETE" });

    // 409 = it's your last device
    if (res.status === 409) {
        return "lastDevice";
    }
    if (!res.ok) {
        throw new Error(`DELETE /api/devices/${id} failed with ${res.status}`);
    }

    return "removed";
}

export async function fetchRecoveryEmail(): Promise<RecoveryEmail> {
    const res = await authedFetch("/api/recovery-email");
    if (!res.ok) {
        throw new Error(`GET /api/recovery-email failed with ${res.status}`);
    }

    return res.json();
}

export async function addRecoveryEmail(
    email: string,
): Promise<AddRecoveryEmailResult> {
    const res = await authedFetch("/api/recovery-email", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ email: email }),
    });

    if (res.status === 400) {
        throw new Error("that doesn't look like an email address");
    }

    // 409 = a confirmed email can't be replaced
    if (res.status === 409) {
        throw new Error("you already have a confirmed recovery email");
    }
    if (!res.ok) {
        throw new Error(`POST /api/recovery-email failed with ${res.status}`);
    }

    const body: AddRecoveryEmailResponse = await res.json();
    if (body.needsApproval) {
        return "needsApproval";
    }

    return "saved";
}

export async function fetchLinks(): Promise<Link[]> {
    const res = await authedFetch("/api/links");
    if (!res.ok) {
        throw new Error(`GET /api/links failed with ${res.status}`);
    }

    return res.json();
}

export async function saveLink(url: string): Promise<SaveResult> {
    const res = await authedFetch("/api/links", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ url: url }),
    });

    // 409 = already in the library
    if (res.status === 409) {
        return "duplicate";
    }

    // 502 = the server couldn't read the page
    if (res.status === 502) {
        return "unreadable";
    }
    if (!res.ok) {
        throw new Error(`POST /api/links failed with ${res.status}`);
    }

    return "saved";
}

export async function lookupLink(url: string): Promise<Link | null> {
    const query = new URLSearchParams();
    query.set("url", url);

    const res = await authedFetch(`/api/links/lookup?${query.toString()}`);
    if (!res.ok) {
        throw new Error(`GET /api/links/lookup failed with ${res.status}`);
    }

    const body: LookupResponse = await res.json();
    if (!body.exists) {
        return null;
    }

    return body.link;
}

// null = nothing fits (404)
export async function fetchPick(
    minutes: number,
    excludeIds: number[],
): Promise<Link | null> {
    const query = new URLSearchParams();
    query.set("minutes", String(minutes));
    if (excludeIds.length > 0) {
        query.set("exclude", excludeIds.join(","));
    }

    const res = await authedFetch(`/api/pick?${query.toString()}`);
    if (res.status === 404) {
        return null;
    }
    if (!res.ok) {
        throw new Error(`GET /api/pick failed with ${res.status}`);
    }

    return res.json();
}

export function createEvent(linkId: number, type: EventType): ReadEvent {
    return {
        id: crypto.randomUUID(),
        linkId: linkId,
        type: type,
        occurredAt: new Date().toISOString(),
    };
}

export async function sendEvents(events: ReadEvent[]): Promise<void> {
    const res = await authedFetch("/api/events", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(events),
    });
    if (!res.ok) {
        throw new Error(`POST /api/events failed with ${res.status}`);
    }
}
