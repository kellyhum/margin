import type { EventType, Link, ReadEvent } from "./types";

// the website leaves VITE_API_URL unset, so calls stay "/api/..." and go through the Vite proxy.
// the extension has no proxy, so it sets the server's full address in .env.local
const apiUrl = import.meta.env.VITE_API_URL ?? "";

export type SaveResult = "saved" | "unreadable" | "duplicate";

type LookupResponse = {
    exists: boolean;
    link: Link | null;
};

type NewDeviceResponse = {
    token: string;
};

export async function createDevice(name: string): Promise<string> {
    const res = await fetch(`${apiUrl}/api/devices`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name: name }),
    });
    if (!res.ok) {
        throw new Error(`POST /api/devices failed with ${res.status}`);
    }

    const body: NewDeviceResponse = await res.json();
    return body.token;
}

export async function fetchLinks(): Promise<Link[]> {
    const res = await fetch(`${apiUrl}/api/links`);
    if (!res.ok) {
        throw new Error(`GET /api/links failed with ${res.status}`);
    }

    return res.json();
}

export async function saveLink(url: string): Promise<SaveResult> {
    const res = await fetch(`${apiUrl}/api/links`, {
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

    const res = await fetch(`${apiUrl}/api/links/lookup?${query.toString()}`);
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

    const res = await fetch(`${apiUrl}/api/pick?${query.toString()}`);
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
    const res = await fetch(`${apiUrl}/api/events`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(events),
    });
    if (!res.ok) {
        throw new Error(`POST /api/events failed with ${res.status}`);
    }
}
