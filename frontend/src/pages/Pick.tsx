import { useEffect, useState } from "react";
import type { EventType, Link } from "../lib/types";
import { createEvent, fetchPick, sendEvents } from "../lib/api";
import { getErrorMessage } from "../lib/errors";
import { readingMinutes, siteOf } from "../lib/format";
import { Header, pillClass } from "../components/Header";

type MinuteOption = {
    minutes: number;
    label: string;
};

const minuteOptions: MinuteOption[] = [
    { minutes: 5, label: "5m" },
    { minutes: 10, label: "10m" },
    { minutes: 25, label: "25m" },
    { minutes: 60, label: "1h" },
];

const defaultMinutes = 10;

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

// true if the person is focused on a field, link or button,
// so Enter should do that thing instead of opening the pick
function isFocusedOnSomething(target: EventTarget | null): boolean {
    if (!(target instanceof HTMLElement)) {
        return false;
    }

    const tag = target.tagName;
    return (
        tag === "INPUT" ||
        tag === "TEXTAREA" ||
        tag === "SELECT" ||
        tag === "BUTTON" ||
        tag === "A"
    );
}

// ---------- page ----------

export function Pick() {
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

            // the backend doesn't skip excluded ids yet, so treat a repeat as "nothing else fits"
            if (nextPick !== null && excludeIds.includes(nextPick.id)) {
                setPick(null);
            } else {
                setPick(nextPick);
            }
        } catch (err) {
            setError(getErrorMessage(err));
            setPick(null);
        } finally {
            setLoading(false);
        }
    }

    useEffect(() => {
        loadPick(defaultMinutes, []);
    }, []);

    function handleMinutesChange(newMinutes: number) {
        setMinutes(newMinutes);
        setShownIds([]);
        setDoneMessage(null);
        loadPick(newMinutes, []);
    }

    // true if the event was sent, false if it failed (the error is shown on the page)
    async function sendEvent(
        linkId: number,
        type: EventType,
    ): Promise<boolean> {
        try {
            await sendEvents([createEvent(linkId, type)]);
            return true;
        } catch (err) {
            setError(getErrorMessage(err));
            return false;
        }
    }

    async function handleRead() {
        if (pick === null) {
            return;
        }

        // open first: browsers block new tabs that open after an await
        window.open(pick.url, "_blank", "noreferrer");
        await sendEvent(pick.id, "started");
    }

    async function handleAnother() {
        if (pick === null) {
            return;
        }

        const sent = await sendEvent(pick.id, "skipped");
        if (!sent) {
            return;
        }

        const newShownIds = [...shownIds, pick.id];
        setShownIds(newShownIds);
        setDoneMessage(null);
        loadPick(minutes, newShownIds);
    }

    async function handleDone() {
        if (pick === null) {
            return;
        }

        const sent = await sendEvent(pick.id, "finished");
        if (!sent) {
            return;
        }

        const newShownIds = [...shownIds, pick.id];
        setShownIds(newShownIds);
        setDoneMessage(`✓ finished "${pick.title || siteOf(pick.url)}"`);
        loadPick(minutes, newShownIds);
    }

    useEffect(() => {
        function handleKeyDown(e: KeyboardEvent) {
            if (e.key !== "Enter") {
                return;
            }
            if (isFocusedOnSomething(e.target)) {
                return;
            }

            handleRead();
        }

        window.addEventListener("keydown", handleKeyDown);
        return () => window.removeEventListener("keydown", handleKeyDown);
    }, [pick]);

    const statusMsg = getStatusMsg(loading, error, pick, minutes, shownIds);

    return (
        <div className="mx-auto flex max-w-170 flex-col gap-8 px-6 py-12">
            <Header current="pick" />

            <main className="flex flex-col gap-8">
                <div className="flex flex-col gap-3">
                    <h1 className="text-title font-medium tracking-tight">
                        how long do you have?
                    </h1>
                    <MinutePicker
                        selected={minutes}
                        onChange={handleMinutesChange}
                    />
                </div>

                <section className="flex flex-col gap-2">
                    <h2 className="flex justify-between border-b border-line pb-1.5 font-mono text-xs font-normal text-muted">
                        <span>your pick</span>
                        <span>under {minutes} min</span>
                    </h2>

                    {statusMsg && (
                        <p className="py-2 font-mono text-xs text-muted">
                            {statusMsg}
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
            </main>
        </div>
    );
}

// ---------- pieces of the page ----------

type MinutePickerProps = {
    selected: number;
    onChange: (minutes: number) => void;
};

function MinutePicker({ selected, onChange }: MinutePickerProps) {
    return (
        <div
            className="-ml-2.5 flex gap-1 font-mono text-sm"
            role="group"
            aria-label="Minutes"
        >
            {minuteOptions.map((option) => (
                <button
                    key={option.minutes}
                    type="button"
                    className={pillClass(option.minutes === selected)}
                    aria-pressed={option.minutes === selected}
                    onClick={() => onChange(option.minutes)}
                >
                    {option.label}
                </button>
            ))}
        </div>
    );
}

type PickRowProps = {
    link: Link;
};

function PickRow({ link }: PickRowProps) {
    const minutesToRead = readingMinutes(link.estimatedSecs);

    return (
        <a
            href={link.url}
            target="_blank"
            rel="noreferrer"
            className="group -mx-2 flex flex-col gap-1 rounded-md px-2 py-2 transition-colors hover:bg-accent/7 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
        >
            <span className="flex items-baseline justify-between gap-4">
                <span className="text-row leading-snug font-medium transition-colors group-hover:text-accent">
                    {link.title || siteOf(link.url)}
                </span>
                <span className="font-mono text-xs whitespace-nowrap">
                    {minutesToRead !== null
                        ? `${minutesToRead} min`
                        : link.type}
                </span>
            </span>
            <span className="flex gap-1.5 font-mono text-xs text-muted">
                <span>{link.type}</span>
                {link.category && <span>· #{link.category}</span>}
                <span>· {siteOf(link.url)}</span>
            </span>
        </a>
    );
}

type PickActionsProps = {
    onRead: () => void;
    onAnother: () => void;
    onDone: () => void;
};

function PickActions({ onRead, onAnother, onDone }: PickActionsProps) {
    return (
        <div className="flex items-center gap-5 pt-2 font-mono text-sm">
            <button
                type="button"
                className="cursor-pointer rounded-md bg-accent px-3.5 py-1 text-white hover:bg-accent/90"
                onClick={onRead}
            >
                read ↵
            </button>
            <button
                type="button"
                className="cursor-pointer text-muted hover:text-ink"
                onClick={onAnother}
            >
                another
            </button>
            <button
                type="button"
                className="cursor-pointer text-muted hover:text-ink"
                onClick={onDone}
            >
                done
            </button>
        </div>
    );
}
