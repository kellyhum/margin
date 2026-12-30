import { useEffect, useState } from "react";
import {
    addRecoveryEmail,
    createAuthCode,
    fetchDevices,
    fetchLinks,
    fetchRecoveryEmail,
    removeDevice,
    type AddRecoveryEmailResponse,
    type AuthCodeResponse,
} from "@margin/shared/lib/api";
import type { Device, Link, RecoveryEmail } from "@margin/shared/lib/types";
import { getErrorMessage } from "@margin/shared/lib/errors";
import { shortDate, shortDateTime } from "@margin/shared/lib/format";
import { clearOutbox, sendOutboxToServer } from "@margin/shared/lib/outbox";
import { clearToken } from "@margin/shared/lib/token";
import { Header } from "../components/Header";

const lastDeviceMessage =
    "this is your only device, so signing out would lock you out for good. add another device first, or export your links.";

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

// this device first, then the rest oldest first
function sortDevices(devices: Device[], currentDeviceID: string): Device[] {
    const sorted = [...devices];

    sorted.sort((a, b) => {
        if (a.id === currentDeviceID) {
            return -1;
        }
        if (b.id === currentDeviceID) {
            return 1;
        }
        return a.createdAt.localeCompare(b.createdAt);
    });

    return sorted;
}

function withoutDevice(devices: Device[], deviceID: string): Device[] {
    const remaining: Device[] = [];

    for (const device of devices) {
        if (device.id !== deviceID) {
            remaining.push(device);
        }
    }

    return remaining;
}

function getActionLabel(isCurrent: boolean, isBusy: boolean): string {
    if (isCurrent && isBusy) {
        return "signing out…";
    }
    if (isCurrent) {
        return "sign out";
    }
    if (isBusy) {
        return "removing…";
    }
    return "remove";
}

// null = no recovery email
function getEmailStatus(recovery: RecoveryEmail): string | null {
    if (recovery.setAt === null) {
        return null;
    }

    const added = `added ${shortDate(recovery.setAt)} from ${recovery.deviceName}`;
    if (recovery.confirmedAt === null) {
        return `${added} · not confirmed yet`;
    }
    return `${added} · confirmed`;
}

// null = it was saved
function getNotSavedReason(response: AddRecoveryEmailResponse): string | null {
    if (response.waitUntil !== null) {
        return `not saved: a device was removed recently, so you can add an email after ${shortDateTime(response.waitUntil)}.`;
    }
    if (response.needsApproval) {
        return "not saved: this needs approval from another device.";
    }
    return null;
}

function getEmailButtonLabel(saving: boolean, hasEmail: boolean): string {
    if (saving) {
        return "saving…";
    }
    if (hasEmail) {
        return "replace email";
    }
    return "add email";
}

function getExportFileName(): string {
    const now = new Date();
    const year = now.getFullYear();
    const month = String(now.getMonth() + 1).padStart(2, "0");
    const day = String(now.getDate()).padStart(2, "0");

    return `margin-links-${year}-${month}-${day}.json`;
}

function downloadAsJSON(links: Link[], fileName: string) {
    const json = JSON.stringify(links, null, 4);
    const blob = new Blob([json], { type: "application/json" });
    const blobURL = URL.createObjectURL(blob);

    const anchor = document.createElement("a");
    anchor.href = blobURL;
    anchor.download = fileName;
    anchor.click();

    setTimeout(() => URL.revokeObjectURL(blobURL), 0);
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
                <Devices />
                <RecoveryEmailForm />
                <ExportLinks />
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

// every device on this library. other devices can be removed, this one can sign out
function Devices() {
    const [devices, setDevices] = useState<Device[]>([]);
    const [currentDeviceID, setCurrentDeviceID] = useState<string | null>(null); // null until the list loads
    const [loading, setLoading] = useState(true);
    const [error, setError] = useState<string | null>(null);
    const [busyID, setBusyID] = useState<string | null>(null); // the device a remove or sign out is running for

    useEffect(() => {
        async function load() {
            try {
                const data = await fetchDevices();
                setCurrentDeviceID(data.currentDeviceId);
                setDevices(sortDevices(data.devices, data.currentDeviceId));
            } catch (err) {
                setError(`couldn't load devices: ${getErrorMessage(err)}`);
            } finally {
                setLoading(false);
            }
        }

        load();
    }, []);

    async function remove(device: Device) {
        const confirmed = window.confirm(
            `remove "${device.name}"? it gets signed out and needs a new code to join again.`,
        );
        if (!confirmed) {
            return;
        }

        setBusyID(device.id);
        setError(null);

        try {
            const result = await removeDevice(device.id);
            if (result === "lastDevice") {
                setError(lastDeviceMessage);
                return;
            }

            setDevices(withoutDevice(devices, device.id));
        } catch (err) {
            setError(`couldn't remove ${device.name}: ${getErrorMessage(err)}`);
        } finally {
            setBusyID(null);
        }
    }

    async function signOut(device: Device) {
        const confirmed = window.confirm(
            "sign out of this device? you can join again later with a code from another device.",
        );
        if (!confirmed) {
            return;
        }

        setBusyID(device.id);
        setError(null);

        try {
            // send any reading events still waiting, they can't be sent once this device is signed out
            await sendOutboxToServer();

            const result = await removeDevice(device.id);
            if (result === "lastDevice") {
                setError(lastDeviceMessage);
                setBusyID(null);
                return;
            }

            clearOutbox();
            // main.tsx sends you to /welcome once the token is cleared
            await clearToken();
        } catch (err) {
            setError(`couldn't sign out: ${getErrorMessage(err)}`);
            setBusyID(null);
        }
    }

    function handleAction(device: Device) {
        if (device.id === currentDeviceID) {
            signOut(device);
            return;
        }

        remove(device);
    }

    return (
        <section className="mt-4 flex flex-col gap-3">
            <h2 className="border-b border-line pb-1.5 font-mono text-xs font-normal text-muted">
                your devices
            </h2>
            <p className="max-w-md text-row leading-relaxed text-ink/80">
                removing a device signs it out. it needs a new code to join
                again.
            </p>

            {loading && (
                <p className="font-mono text-xs text-muted">loading…</p>
            )}

            {error && <p className="font-mono text-xs text-muted">{error}</p>}

            {devices.length > 0 && (
                <div className="flex flex-col">
                    {devices.map((device) => (
                        <DeviceRow
                            key={device.id}
                            device={device}
                            isCurrent={device.id === currentDeviceID}
                            isBusy={busyID === device.id}
                            disabled={busyID !== null}
                            onAction={() => handleAction(device)}
                        />
                    ))}
                </div>
            )}
        </section>
    );
}

type DeviceRowProps = {
    device: Device;
    isCurrent: boolean; // this row is the device you're on
    isBusy: boolean; // this row's remove or sign out is running
    disabled: boolean; // any remove or sign out is running
    onAction: () => void;
};

// name, "this device" tag and when it was added on the left; remove or sign out on the right
function DeviceRow({
    device,
    isCurrent,
    isBusy,
    disabled,
    onAction,
}: DeviceRowProps) {
    return (
        <div className="-mx-2 flex items-baseline justify-between gap-4 rounded-md px-2 py-1.5">
            <span className="flex flex-wrap items-baseline gap-x-2.5 gap-y-0.5">
                <span className="text-row leading-snug">{device.name}</span>
                {isCurrent && (
                    <span className="rounded-md bg-accent/12 px-2 py-0.5 font-mono text-xs text-accent">
                        this device
                    </span>
                )}
                <span className="font-mono text-xs text-muted">
                    added {shortDate(device.createdAt)}
                </span>
            </span>

            <button
                type="button"
                className="cursor-pointer font-mono text-sm whitespace-nowrap text-muted hover:text-ink disabled:cursor-default disabled:opacity-60"
                disabled={disabled}
                onClick={onAction}
            >
                {getActionLabel(isCurrent, isBusy)}
            </button>
        </div>
    );
}

// adds the email that gets you back in after losing every device
function RecoveryEmailForm() {
    const [recovery, setRecovery] = useState<RecoveryEmail | null>(null); // null until it loads
    const [email, setEmail] = useState("");
    const [saving, setSaving] = useState(false);
    const [notSavedReason, setNotSavedReason] = useState<string | null>(null);
    const [error, setError] = useState<string | null>(null);

    let status: string | null = null;
    let isConfirmed = false;
    if (recovery !== null) {
        status = getEmailStatus(recovery);
        isConfirmed = recovery.confirmedAt !== null;
    }

    useEffect(() => {
        async function load() {
            try {
                setRecovery(await fetchRecoveryEmail());
            } catch (err) {
                setError(
                    `couldn't load your recovery email: ${getErrorMessage(err)}`,
                );
            }
        }

        load();
    }, []);

    async function handleSubmit(e: React.FormEvent<HTMLFormElement>) {
        e.preventDefault();

        const trimmed = email.trim();
        if (trimmed === "") {
            setError("enter an email address");
            return;
        }

        setSaving(true);
        setNotSavedReason(null);
        setError(null);

        try {
            const response = await addRecoveryEmail(trimmed);
            const reason = getNotSavedReason(response);
            if (reason !== null) {
                setNotSavedReason(reason);
                return;
            }

            setEmail("");
            setRecovery(await fetchRecoveryEmail());
        } catch (err) {
            setError(`couldn't save the email: ${getErrorMessage(err)}`);
        } finally {
            setSaving(false);
        }
    }

    return (
        <section className="mt-4 flex flex-col gap-3">
            <h2 className="border-b border-line pb-1.5 font-mono text-xs font-normal text-muted">
                recovery email
            </h2>
            <p className="max-w-md text-row leading-relaxed text-ink/80">
                for getting back into your library if you lose every device.
                margin doesn't store the address itself, so it can't show it
                here.
            </p>

            {status && <p className="font-mono text-xs text-muted">{status}</p>}

            {notSavedReason && (
                <p className="max-w-md font-mono text-xs text-muted">
                    {notSavedReason}
                </p>
            )}

            {error && <p className="font-mono text-xs text-muted">{error}</p>}

            {recovery !== null && !isConfirmed && (
                <form className="flex flex-col gap-3" onSubmit={handleSubmit}>
                    <input
                        className="w-full max-w-xs rounded-md border border-line bg-transparent px-2.5 py-1 font-mono text-sm outline-none placeholder:text-muted focus:border-accent"
                        type="email"
                        autoComplete="email"
                        aria-label="recovery email"
                        placeholder="e.g. you@example.com"
                        value={email}
                        onChange={(e) => setEmail(e.target.value)}
                    />
                    <button
                        type="submit"
                        className="w-fit cursor-pointer rounded-md bg-accent px-3.5 py-1 font-mono text-sm text-white hover:bg-accent/90 disabled:cursor-default disabled:opacity-60"
                        disabled={saving}
                    >
                        {getEmailButtonLabel(saving, status !== null)}
                    </button>
                </form>
            )}
        </section>
    );
}

// downloads every saved link, so there's a copy outside margin
function ExportLinks() {
    const [exporting, setExporting] = useState(false);
    const [error, setError] = useState<string | null>(null);

    async function exportLinks() {
        setExporting(true);
        setError(null);

        try {
            const links = await fetchLinks();
            downloadAsJSON(links, getExportFileName());
        } catch (err) {
            setError(getErrorMessage(err));
        } finally {
            setExporting(false);
        }
    }

    return (
        <section className="mt-4 flex flex-col gap-3">
            <h2 className="border-b border-line pb-1.5 font-mono text-xs font-normal text-muted">
                export
            </h2>
            <p className="max-w-md text-row leading-relaxed text-ink/80">
                download every saved link, with your reading progress, as a json
                file.
            </p>

            {error && (
                <p className="font-mono text-xs text-muted">
                    couldn't export: {error}
                </p>
            )}

            <button
                type="button"
                className="w-fit cursor-pointer rounded-md bg-accent px-3.5 py-1 font-mono text-sm text-white hover:bg-accent/90 disabled:cursor-default disabled:opacity-60"
                disabled={exporting}
                onClick={exportLinks}
            >
                {exporting ? "exporting…" : "export links"}
            </button>
        </section>
    );
}
