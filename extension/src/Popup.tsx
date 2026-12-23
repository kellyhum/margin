import { useEffect, useState } from "react";
import { getErrorMessage } from "@margin/shared/lib/errors";
import { siteOf } from "@margin/shared/lib/format";
import { sendOutboxToServer } from "@margin/shared/lib/outbox";
import { usePick } from "@margin/shared/hooks/usePick";
import { MinutePicker } from "@margin/shared/components/MinutePicker";
import { PickRow } from "@margin/shared/components/PickRow";
import { PickActions } from "@margin/shared/components/PickActions";
import { getCurrentTab, isSaveable, type CurrentTab } from "./lib/tab";
import { PopupHeader } from "./components/PopupHeader";
import { lookupLink, saveLink } from "@margin/shared/lib/api";
import { getToken, onTokenCleared } from "@margin/shared/lib/token";
import { NewDeviceLanding } from "@margin/shared/components/NewDeviceLanding";

type TokenState = "checking" | "missing" | "present";

type SaveState =
    | "idle"
    | "checking"
    | "saving"
    | "saved"
    | "duplicate"
    | "unreadable"
    | "error";

const defaultMinutes = 10;

// ---------- popup ----------

// no token yet = show the welcome form instead
export function Popup() {
    const [tokenState, setTokenState] = useState<TokenState>("checking");

    useEffect(() => {
        async function checkToken() {
            const token = await getToken();
            setTokenState(token === null ? "missing" : "present");
        }

        checkToken();
        onTokenCleared(() => setTokenState("missing"));
    }, []);

    if (tokenState === "checking") {
        return null;
    }

    if (tokenState === "missing") {
        return <PopupWelcome onStarted={() => setTokenState("present")} />;
    }

    return <PopupHome />;
}

function PopupHome() {
    const [tab, setTab] = useState<CurrentTab | null>(null);
    const [saveState, setSaveState] = useState<SaveState>("idle");
    const [saveError, setSaveError] = useState<string | null>(null);
    const picker = usePick(defaultMinutes);

    // the popup only runs while it's open, so retry anything waiting each time it opens.
    // state is only set inside .then callbacks, not directly in the effect (react-hooks/set-state-in-effect)
    useEffect(() => {
        getCurrentTab().then((currentTab) => {
            setTab(currentTab);

            if (currentTab === null || !isSaveable(currentTab.url)) {
                return;
            }

            // check if this page is already saved
            setSaveState("checking");
            lookupLink(currentTab.url)
                .then((savedLink) => {
                    if (savedLink !== null) {
                        setSaveState("duplicate");
                    } else {
                        setSaveState("idle");
                    }
                })
                .catch((err) => {
                    console.warn("could not check if page is saved", err);
                    setSaveState("idle");
                });
        });

        sendOutboxToServer();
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
                    selected={picker.minutes}
                    onChange={picker.changeMinutes}
                />
            </section>

            <section className="flex flex-col gap-2">
                <h2 className="flex justify-between border-b border-line pb-1.5 font-mono text-xs font-normal text-muted">
                    <span>your pick</span>
                    <span>under {picker.minutes} min</span>
                </h2>

                {picker.statusMsg && (
                    <p className="py-2 font-mono text-xs text-muted">
                        {picker.statusMsg}
                    </p>
                )}

                {!picker.loading && picker.pick !== null && (
                    <PickRow link={picker.pick} />
                )}

                {picker.doneMessage && (
                    <p className="font-mono text-xs text-accent">
                        {picker.doneMessage}
                    </p>
                )}

                {!picker.loading && picker.pick !== null && (
                    <PickActions
                        onRead={picker.read}
                        onAnother={picker.another}
                        onDone={picker.done}
                    />
                )}
            </section>
        </div>
    );
}

// ---------- pieces of the popup ----------

function PopupWelcome({ onStarted }: { onStarted: () => void }) {
    return (
        <div className="flex flex-col gap-6 p-5">
            <PopupHeader />

            <section className="flex flex-col gap-2">
                <h2 className="text-row font-medium">welcome to margin</h2>
                <p className="text-xs leading-relaxed text-ink/80">
                    save pages now, read them when you have a few minutes. no
                    account or password: this device gets its own key.
                </p>
            </section>

            <NewDeviceLanding onStarted={onStarted} />
        </div>
    );
}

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
                can't save this page, only https websites.
            </p>
        );
    }

    if (saveState === "saving") {
        return <p className="font-mono text-xs text-muted">saving…</p>;
    }

    if (saveState === "checking") {
        return <p className="font-mono text-xs text-muted">checking…</p>;
    }

    if (saveState === "saved") {
        return (
            <p className="font-mono text-xs text-accent">
                ✓ saved to your queue
            </p>
        );
    }

    if (saveState === "duplicate") {
        return (
            <p className="font-mono text-xs text-muted">
                ✓ already in your queue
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
