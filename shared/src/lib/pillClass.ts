// shared look for the minute pills
export function pillClass(isActive: boolean): string {
    if (isActive) {
        return "cursor-pointer rounded-md bg-accent/12 px-2.5 py-0.5 text-accent";
    }
    return "cursor-pointer rounded-md px-2.5 py-0.5 text-muted hover:text-ink";
}
