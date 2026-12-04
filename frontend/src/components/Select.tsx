import type { ReactNode } from "react";

type SelectProps = {
    label: string;
    value: string;
    onChange: (value: string) => void;
    children: ReactNode;
};

export function Select({ label, value, onChange, children }: SelectProps) {
    return (
        <label className="inline-flex items-center gap-1.5">
            {label}

            <span className="relative">
                <select
                    value={value}
                    onChange={(e) => {
                        onChange(e.target.value);
                        e.target.blur(); // let go of the dropdown once you've picked
                    }}
                    className="cursor-pointer appearance-none rounded-md bg-transparent py-0.5 pr-6 pl-2.5 font-mono text-xs text-ink outline-none hover:bg-accent/7"
                >
                    {children}
                </select>

                <svg
                    aria-hidden="true"
                    viewBox="0 0 10 6"
                    className="pointer-events-none absolute top-1/2 right-2 w-2.5 -translate-y-1/2 text-muted"
                >
                    <path
                        d="M1 1l4 4 4-4"
                        fill="none"
                        stroke="currentColor"
                        strokeWidth="1.5"
                        strokeLinecap="round"
                        strokeLinejoin="round"
                    />
                </svg>
            </span>
        </label>
    );
}
