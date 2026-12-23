import { useState } from "react";
import { createDevice, pairDevice } from "../lib/api";
import { getErrorMessage } from "../lib/errors";
import { saveToken } from "../lib/token";
import { clearOutbox } from "../lib/outbox";

// matches maxDeviceNameLength in the backend
const maxDeviceNameLength = 30;
// matches the %06d auth codes from the backend
const authCodeLength = 6;

type Mode = "fresh" | "join";

type NewDeviceLandingProps = {
    onStarted: () => void; // token alr saved when this runs
};

function getSubmitLabel(mode: Mode, starting: boolean): string {
    if (mode === "join" && starting) {
        return "joining…";
    }
    if (mode === "join") {
        return "join";
    }
    if (starting) {
        return "starting…";
    }
    return "start fresh";
}

export function NewDeviceLanding({ onStarted }: NewDeviceLandingProps) {
    const [mode, setMode] = useState<Mode>("fresh");
    const [name, setName] = useState("");
    const [code, setCode] = useState("");
    const [starting, setStarting] = useState(false);
    const [error, setError] = useState<string | null>(null);

    function switchMode() {
        setMode(mode === "fresh" ? "join" : "fresh");
        setError(null);
    }

    // digits only, so pasting "123 456" still works
    function handleCodeChange(value: string) {
        setCode(value.replace(/\D/g, "").slice(0, authCodeLength));
    }

    async function handleSubmit(e: React.FormEvent<HTMLFormElement>) {
        e.preventDefault();

        const trimmed = name.trim();
        if (trimmed === "") {
            setError("give this device a name");
            return;
        }
        if (mode === "join" && code.length !== authCodeLength) {
            setError(
                `enter the ${authCodeLength}-digit code from your other device`,
            );
            return;
        }

        setStarting(true);
        setError(null);

        try {
            let token: string;
            if (mode === "join") {
                token = await pairDevice(code, trimmed);
            } else {
                token = await createDevice(trimmed);
            }

            await saveToken(token);
            clearOutbox();
            onStarted();
        } catch (err) {
            const action = mode === "join" ? "join" : "start";
            setError(`couldn't ${action}: ${getErrorMessage(err)}`);
            setStarting(false);
        }
    }

    return (
        <form className="flex flex-col gap-3" onSubmit={handleSubmit}>
            <label className="flex flex-col gap-1.5">
                <span className="font-mono text-xs text-muted">
                    name this device
                </span>
                <input
                    className="w-full max-w-xs rounded-md border border-line bg-transparent px-2.5 py-1 font-mono text-sm outline-none placeholder:text-muted focus:border-accent"
                    type="text"
                    placeholder="e.g. laptop"
                    value={name}
                    maxLength={maxDeviceNameLength}
                    onChange={(e) => setName(e.target.value)}
                />
            </label>

            {mode === "join" && (
                <label className="flex flex-col gap-1.5">
                    <span className="font-mono text-xs text-muted">
                        code from your other device
                    </span>
                    <input
                        className="w-full max-w-xs rounded-md border border-line bg-transparent px-2.5 py-1 font-mono text-sm tracking-widest outline-none placeholder:tracking-normal placeholder:text-muted focus:border-accent"
                        type="text"
                        inputMode="numeric"
                        autoComplete="one-time-code"
                        placeholder="e.g. 042917"
                        value={code}
                        onChange={(e) => handleCodeChange(e.target.value)}
                    />
                    <span className="font-mono text-xs text-muted">
                        on that device: settings → add a device
                    </span>
                </label>
            )}

            {error && <p className="font-mono text-xs text-muted">{error}</p>}

            <div className="flex flex-wrap items-center gap-x-5 gap-y-2 font-mono text-sm">
                <button
                    type="submit"
                    className="w-fit cursor-pointer rounded-md bg-accent px-3.5 py-1 font-mono text-sm text-white hover:bg-accent/90 disabled:cursor-default disabled:opacity-60"
                    disabled={starting}
                >
                    {getSubmitLabel(mode, starting)}
                </button>
                <button
                    type="button"
                    className="cursor-pointer text-muted hover:text-ink disabled:cursor-default disabled:opacity-60"
                    disabled={starting}
                    onClick={switchMode}
                >
                    {mode === "fresh"
                        ? "i already use margin"
                        : "start fresh instead"}
                </button>
            </div>
        </form>
    );
}
