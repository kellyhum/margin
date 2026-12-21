import type { ReadEvent } from "./types";
import { sendEvents } from "./api";

const outboxKey = "marginOutbox";

function readOutbox(): ReadEvent[] {
    try {
        const text = localStorage.getItem(outboxKey);
        if (text === null) {
            return [];
        }

        return JSON.parse(text);
    } catch (err) {
        // corrupt json, or localStorage is blocked
        console.warn("could not read outbox", err);
        return [];
    }
}

function replaceOutbox(events: ReadEvent[]) {
    try {
        localStorage.setItem(outboxKey, JSON.stringify(events));
    } catch (err) {
        console.warn("could not save outbox", err);
    }
}

// for "start fresh": events from the old library can't be sent with the new token.
// the server 404s the whole batch, so they'd block every new event too
export function clearOutbox() {
    replaceOutbox([]);
}

export function addToOutbox(event: ReadEvent) {
    const events = readOutbox();
    events.push(event);
    replaceOutbox(events);
}

export async function sendOutboxToServer(): Promise<void> {
    const events = readOutbox();
    if (events.length === 0) {
        return;
    }

    try {
        const sentIds: string[] = [];
        for (const event of events) {
            sentIds.push(event.id);
        }

        await sendEvents(events);

        // re-read in case new events were added while sending
        const newEvents = readOutbox();
        const notSentEvents: ReadEvent[] = [];
        for (const event of newEvents) {
            if (!sentIds.includes(event.id)) {
                notSentEvents.push(event);
            }
        }

        replaceOutbox(notSentEvents);
    } catch (err) {
        // leave everything in the outbox for the next try
        console.warn("could not send outbox", err);
    }
}
