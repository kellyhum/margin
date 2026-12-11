import type { EventType, Link, ReadEvent } from "./types";

export async function fetchLinks(): Promise<Link[]> {
    const res = await fetch("/api/links");
    if (!res.ok) {
        throw new Error(`GET /api/links failed with ${res.status}`);
    }

    return res.json();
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

    const res = await fetch(`/api/pick?${query.toString()}`);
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
    const res = await fetch("/api/events", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(events),
    });

    if (!res.ok) {
        throw new Error(`POST /api/events failed with ${res.status}`);
    }
}
