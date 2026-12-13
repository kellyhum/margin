type PickActionsProps = {
    onRead: () => void;
    onAnother: () => void;
    onDone: () => void;
};

export function PickActions({ onRead, onAnother, onDone }: PickActionsProps) {
    return (
        <div className="flex items-center gap-5 pt-1 font-mono text-sm">
            <button
                type="button"
                className="cursor-pointer rounded-md bg-accent px-3.5 py-1 text-white hover:bg-accent/90"
                onClick={onRead}
            >
                read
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
