import { useEffect, useState } from "react";
import { createAuthCode, type AuthCodeResponse } from "@margin/shared/lib/api";
import { getErrorMessage } from "@margin/shared/lib/errors";
import { Header } from "../components/Header";

// ---------- helpers ----------

// whole seconds until the code expires, 0 once it has
function secondsUntil(expiresAt: string, now: number): number {
    const msLeft = new Date(expiresAt).getTime() - now;
    return Math.max(0, Math.ceil(msLeft / 1000));
}

function getButtonLabel(
    loading: boolean,
    authCode: AuthCodeResponse | null,
): string {
    if (loading) {
        return "getting a code…";
    }
    if (authCode !== null) {
        return "get a new code";
    }
    return "get a code";
}

// ---------- page ----------

export function Settings() {
    return (
        <div className="mx-auto flex max-w-170 flex-col gap-8 px-6 py-12">
            <Header current="settings" />

            <main className="flex flex-col gap-4">
                <h1 className="text-title font-medium tracking-tight">
                    settings
                </h1>

                <AddDevice />
            </main>
        </div>
    );
}

// ---------- pieces of the page ----------

// shows a one-time code that another device types in on its welcome screen
function AddDevice() {
    const [authCode, setAuthCode] = useState<AuthCodeResponse | null>(null);
    const [now, setNow] = useState(0); // set to Date.now() whenever a code arrives, then once a second
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState<string | null>(null);

    let secondsLeft = 0;
    if (authCode !== null) {
        secondsLeft = secondsUntil(authCode.expiresAt, now);
    }
    const codeIsLive = secondsLeft > 0;

    // tick while a code is showing, so the countdown moves and the code hides once it expires
    useEffect(() => {
        if (!codeIsLive) {
            return;
        }

        const timer = setInterval(() => setNow(Date.now()), 1000);
        return () => clearInterval(timer);
    }, [codeIsLive]);

    async function getCode() {
        setLoading(true);
        setError(null);

        try {
            const data = await createAuthCode();
            setNow(Date.now());
            setAuthCode(data);
        } catch (err) {
            setError(getErrorMessage(err));
        } finally {
            setLoading(false);
        }
    }

    return (
        <section className="mt-4 flex flex-col gap-3">
            <h2 className="border-b border-line pb-1.5 font-mono text-xs font-normal text-muted">
                add a device
            </h2>
            <p className="max-w-md text-row leading-relaxed text-ink/80">
                to use this library on another device or in the extension, get a
                code here. then on that device, pick "i already use margin" and
                type it in.
            </p>

            {authCode !== null && codeIsLive && (
                <div className="flex flex-col gap-1">
                    <span className="font-mono text-title tracking-widest">
                        {authCode.authCode}
                    </span>
                    <span className="font-mono text-xs text-muted">
                        expires in {secondsLeft}s · works once
                    </span>
                </div>
            )}

            {authCode !== null && !codeIsLive && (
                <p className="font-mono text-xs text-muted">
                    that code expired. get a new one if you still need it.
                </p>
            )}

            {error && (
                <p className="font-mono text-xs text-muted">
                    couldn't get a code: {error}
                </p>
            )}

            <button
                type="button"
                className="w-fit cursor-pointer rounded-md bg-accent px-3.5 py-1 font-mono text-sm text-white hover:bg-accent/90 disabled:cursor-default disabled:opacity-60"
                disabled={loading}
                onClick={getCode}
            >
                {getButtonLabel(loading, authCode)}
            </button>
        </section>
    );
}
