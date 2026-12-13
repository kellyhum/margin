import { useEffect, useState } from "react";
import type { EventType, Link } from "./lib/types";
import { createEvent, fetchPick, saveLink } from "./lib/api";
import { getErrorMessage } from "./lib/errors";
import { siteOf } from "./lib/format";
import { addToOutbox, sendOutboxToServer } from "./lib/outbox";
import { getCurrentTab, isSaveable, type CurrentTab } from "./lib/tab";
import { PopupHeader } from "./components/PopupHeader";
import { MinutePicker } from "./components/MinutePicker";
import { PickRow } from "./components/PickRow";
import { PickActions } from "./components/PickActions";

type SaveState = "idle" | "saving" | "saved" | "unreadable" | "error";

const defaultMinutes = 10;

// ---------- helpers ----------

function getPickStatusMsg(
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

// ---------- popup ----------

export function Popup() {
    const [tab, setTab] = useState<CurrentTab | null>(null);
    const [saveState, setSaveState] = useState<SaveState>("idle");
    const [saveError, setSaveError] = useState<string | null>(null);

    const [minutes, setMinutes] = useState(defaultMinutes);
    const [pick, setPick] = useState<Link | null>(null);
    const [shownIds, setShownIds] = useState<number[]>([]);
    const [loading, setLoading] = useState(true);
    const [error, setError] = useState<string | null>(null);
    const [doneMessage, setDoneMessage] = useState<string | null>(null);

    async function loadTab() {
        const currentTab = await getCurrentTab();
        setTab(currentTab);
    }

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
        loadTab();
        sendOutboxToServer();
        loadPick(defaultMinutes, []);
    }, []);

    async function handleSave() {
        if (tab === null) {
            return;
        }

        setSaveState("saving");
        setSaveError(null);

        try {
            const result = await saveLink(tab.url);
            setSaveState(result);
        } catch (err) {
            setSaveError(getErrorMessage(err));
            setSaveState("error");
        }
    }

    async function sendEvent(linkId: number, type: EventType) {
        addToOutbox(createEvent(linkId, type));
        await sendOutboxToServer();
    }

    function handleMinutesChange(newMinutes: number) {
        setMinutes(newMinutes);
        setShownIds([]);
        setDoneMessage(null);
        loadPick(newMinutes, []);
    }

    async function handleRead() {
        if (pick === null) {
            return;
        }

        addToOutbox(createEvent(pick.id, "started"));
        window.open(pick.url, "_blank", "noreferrer");
        await sendOutboxToServer();
    }

    async function handleAnother() {
        if (pick === null) {
            return;
        }

        await sendEvent(pick.id, "skipped");

        const newShownIds = [...shownIds, pick.id];
        setShownIds(newShownIds);
        setDoneMessage(null);
        loadPick(minutes, newShownIds);
    }

    async function handleDone() {
        if (pick === null) {
            return;
        }

        await sendEvent(pick.id, "finished");

        const newShownIds = [...shownIds, pick.id];
        setShownIds(newShownIds);
        setDoneMessage(`✓ finished "${pick.title || siteOf(pick.url)}"`);
        loadPick(minutes, newShownIds);
    }

    const pickStatusMsg = getPickStatusMsg(
        loading,
        error,
        pick,
        minutes,
        shownIds,
    );

    return (
        <div className="flex flex-col gap-6 p-5">
            <PopupHeader />

            <ThisPage
                tab={tab}
                saveState={saveState}
                saveError={saveError}
                onSave={handleSave}
            />

            <section className="flex flex-col gap-2">
                <h2 className="text-row font-normal">how long do you have?</h2>
                <MinutePicker
                    selected={minutes}
                    onChange={handleMinutesChange}
                />
            </section>

            <section className="flex flex-col gap-2">
                <h2 className="flex justify-between border-b border-line pb-1.5 font-mono text-xs font-normal text-muted">
                    <span>your pick</span>
                    <span>under {minutes} min</span>
                </h2>

                {pickStatusMsg && (
                    <p className="py-2 font-mono text-xs text-muted">
                        {pickStatusMsg}
                    </p>
                )}

                {!loading && pick !== null && <PickRow link={pick} />}

                {doneMessage && (
                    <p className="font-mono text-xs text-accent">
                        {doneMessage}
                    </p>
                )}

                {!loading && pick !== null && (
                    <PickActions
                        onRead={handleRead}
                        onAnother={handleAnother}
                        onDone={handleDone}
                    />
                )}
            </section>
        </div>
    );
}

// ---------- pieces of the popup ----------

type ThisPageProps = {
    tab: CurrentTab | null;
    saveState: SaveState;
    saveError: string | null;
    onSave: () => void;
};

function ThisPage({ tab, saveState, saveError, onSave }: ThisPageProps) {
    return (
        <section className="flex flex-col gap-2">
            <h2 className="border-b border-line pb-1.5 font-mono text-xs font-normal text-muted">
                this page
            </h2>

            {tab !== null && (
                <>
                    <span className="text-row leading-snug font-medium">
                        {tab.title}
                    </span>
                    <span className="font-mono text-xs text-muted">
                        {siteOf(tab.url)}
                    </span>
                </>
            )}

            <SaveArea
                tab={tab}
                saveState={saveState}
                saveError={saveError}
                onSave={onSave}
            />
        </section>
    );
}

function SaveArea({ tab, saveState, saveError, onSave }: ThisPageProps) {
    if (tab === null || !isSaveable(tab.url)) {
        return (
            <p className="font-mono text-xs text-muted">
                can't save browser pages, only websites.
            </p>
        );
    }

    if (saveState === "saving") {
        return <p className="font-mono text-xs text-muted">saving…</p>;
    }

    if (saveState === "saved") {
        return (
            <p className="font-mono text-xs text-accent">
                ✓ saved to your queue
            </p>
        );
    }

    if (saveState === "unreadable") {
        return (
            <div className="flex flex-col gap-2">
                <p className="text-xs leading-relaxed text-ink/80">
                    margin couldn't find the text on this page, so it can't tell
                    how long it takes to read.
                </p>
                <button
                    type="button"
                    className="w-fit cursor-pointer font-mono text-sm text-muted hover:text-ink"
                    onClick={onSave}
                >
                    try again
                </button>
            </div>
        );
    }

    return (
        <div className="flex flex-col gap-2">
            {saveState === "error" && (
                <p className="font-mono text-xs text-muted">
                    couldn't save: {saveError}
                </p>
            )}
            <button
                type="button"
                className="w-fit cursor-pointer rounded-md bg-accent px-3.5 py-1 font-mono text-sm text-white hover:bg-accent/90"
                onClick={onSave}
            >
                save
            </button>
        </div>
    );
}
