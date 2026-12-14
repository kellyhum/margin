import { useEffect } from "react";
import { usePick } from "@margin/shared/hooks/usePick";
import { MinutePicker } from "@margin/shared/components/MinutePicker";
import { PickRow } from "@margin/shared/components/PickRow";
import { PickActions } from "@margin/shared/components/PickActions";
import { Header } from "../components/Header";

const defaultMinutes = 10;

// ---------- helpers ----------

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
    const picker = usePick(defaultMinutes);

    useEffect(() => {
        function handleKeyDown(e: KeyboardEvent) {
            if (e.key !== "Enter") {
                return;
            }
            if (isFocusedOnSomething(e.target)) {
                return;
            }

            picker.read();
        }

        window.addEventListener("keydown", handleKeyDown);
        return () => window.removeEventListener("keydown", handleKeyDown);
    }, [picker]);

    return (
        <div className="mx-auto flex max-w-170 flex-col gap-8 px-6 py-12">
            <Header current="pick" />

            <main className="flex flex-col gap-8">
                <div className="flex flex-col gap-3">
                    <h1 className="text-title font-medium tracking-tight">
                        how long do you have?
                    </h1>
                    <MinutePicker
                        selected={picker.minutes}
                        onChange={picker.changeMinutes}
                    />
                </div>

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
                            showEnterHint={true}
                        />
                    )}
                </section>
            </main>
        </div>
    );
}
