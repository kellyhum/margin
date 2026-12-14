import { useEffect, useState } from "react";
import type { EventType, Link } from "../lib/types";
import { createEvent, fetchPick } from "../lib/api";
import { getErrorMessage } from "../lib/errors";
import { siteOf } from "../lib/format";
import { addToOutbox, sendOutboxToServer } from "../lib/outbox";

// ---------- helpers ----------

function getStatusMsg(
    loading: boolean,
    error: string | null,
    pick: Link | null,
    minutes: number,
    shownIds: number[],
): string | null {
    if (loading) {
        return "finding something…";
    }
    if (error) {
        return `something went wrong: ${error}`;
    }
    if (pick !== null) {
        return null;
    }
    if (shownIds.length > 0) {
        return `that's everything that fits in ${minutes} min. try a longer time.`;
    }
    return `nothing fits in ${minutes} min. try a longer time.`;
}

// saved on this device first, then sent. if sending fails (or the popup closes first),
// the outbox sends it next time
async function sendEvent(linkId: number, type: EventType) {
    addToOutbox(createEvent(linkId, type));
    await sendOutboxToServer();
}

// ---------- hook ----------

// everything the pick page and the popup share: the minutes, the current pick, and read / another / done
export function usePick(defaultMinutes: number) {
    const [minutes, setMinutes] = useState(defaultMinutes);
    const [pick, setPick] = useState<Link | null>(null);
    const [shownIds, setShownIds] = useState<number[]>([]);
    const [loading, setLoading] = useState(true);
    const [error, setError] = useState<string | null>(null);
    const [doneMessage, setDoneMessage] = useState<string | null>(null);

    async function loadPick(forMinutes: number, excludeIds: number[]) {
        setLoading(true);
        setError(null);

        try {
            const nextPick = await fetchPick(forMinutes, excludeIds);
            setPick(nextPick);
        } catch (err) {
            setError(getErrorMessage(err));
            setPick(null);
        } finally {
            setLoading(false);
        }
    }

    useEffect(() => {
        loadPick(defaultMinutes, []);
    }, [defaultMinutes]);

    function changeMinutes(newMinutes: number) {
        setMinutes(newMinutes);
        setShownIds([]);
        setDoneMessage(null);
        loadPick(newMinutes, []);
    }

    async function read() {
        if (pick === null) {
            return;
        }

        // save the event before opening the tab: browsers block new tabs opened after an await,
        // and the extension popup closes as soon as the new tab opens
        addToOutbox(createEvent(pick.id, "started"));
        window.open(pick.url, "_blank", "noreferrer");
        await sendOutboxToServer();
    }

    async function another() {
        if (pick === null) {
            return;
        }

        await sendEvent(pick.id, "skipped");

        const newShownIds = [...shownIds, pick.id];
        setShownIds(newShownIds);
        setDoneMessage(null);
        loadPick(minutes, newShownIds);
    }

    async function done() {
        if (pick === null) {
            return;
        }

        await sendEvent(pick.id, "finished");

        const newShownIds = [...shownIds, pick.id];
        setShownIds(newShownIds);
        setDoneMessage(`✓ finished "${pick.title || siteOf(pick.url)}"`);
        loadPick(minutes, newShownIds);
    }

    const statusMsg = getStatusMsg(loading, error, pick, minutes, shownIds);

    return {
        minutes,
        pick,
        loading,
        statusMsg,
        doneMessage,
        changeMinutes,
        read,
        another,
        done,
    };
}
