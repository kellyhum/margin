import type { EventType, Link, ReadEvent } from "./types";

// the extension has no proxy, so it needs the server's full address (set in .env.development)
const apiUrl = import.meta.env.VITE_API_URL;

export type SaveResult = "saved" | "unreadable";

export async function saveLink(url: string): Promise<SaveResult> {
    const res = await fetch(`${apiUrl}/api/links`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ url: url }),
    });

    if (res.status === 502) {
        return "unreadable";
    }
    if (!res.ok) {
        throw new Error(`POST /api/links failed with ${res.status}`);
    }

    return "saved";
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
        deviceCreatedAt: new Date().toISOString(),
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
