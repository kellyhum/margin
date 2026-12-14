type PickActionsProps = {
    onRead: () => void;
    onAnother: () => void;
    onDone: () => void;
    showEnterHint?: boolean; // the website shows "read ↵" because Enter opens the pick
};

export function PickActions({
    onRead,
    onAnother,
    onDone,
    showEnterHint = false,
}: PickActionsProps) {
    return (
        <div className="flex items-center gap-5 pt-2 font-mono text-sm">
            <button
                type="button"
                className="cursor-pointer rounded-md bg-accent px-3.5 py-1 text-white hover:bg-accent/90"
                onClick={onRead}
            >
                {showEnterHint ? "read ↵" : "read"}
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
