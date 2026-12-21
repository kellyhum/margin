import { useState } from "react";
import { createDevice } from "../lib/api";
import { getErrorMessage } from "../lib/errors";
import { saveToken } from "../lib/token";
import { clearOutbox } from "../lib/outbox";

// matches maxDeviceNameLength in the backend
const maxDeviceNameLength = 30;

type NewDeviceLandingProps = {
    onStarted: () => void; // token alr saved when this runs
};

export function NewDeviceLanding({ onStarted }: NewDeviceLandingProps) {
    const [name, setName] = useState("");
    const [starting, setStarting] = useState(false);
    const [error, setError] = useState<string | null>(null);

    async function handleSubmit(e: React.FormEvent<HTMLFormElement>) {
        e.preventDefault();

        const trimmed = name.trim();
        if (trimmed === "") {
            setError("give this device a name");
            return;
        }

        setStarting(true);
        setError(null);

        try {
            const token = await createDevice(trimmed);
            await saveToken(token);
            clearOutbox();
            onStarted();
        } catch (err) {
            setError(`couldn't start: ${getErrorMessage(err)}`);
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

            {error && <p className="font-mono text-xs text-muted">{error}</p>}

            <button
                type="submit"
                className="w-fit cursor-pointer rounded-md bg-accent px-3.5 py-1 font-mono text-sm text-white hover:bg-accent/90 disabled:cursor-default disabled:opacity-60"
                disabled={starting}
            >
                {starting ? "starting…" : "start fresh"}
            </button>
        </form>
    );
}
