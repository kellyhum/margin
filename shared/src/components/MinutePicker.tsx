import { pillClass } from "../lib/pillClass";

type MinuteOption = {
    minutes: number;
    label: string;
};

const minuteOptions: MinuteOption[] = [
    { minutes: 5, label: "5m" },
    { minutes: 10, label: "10m" },
    { minutes: 25, label: "25m" },
    { minutes: 60, label: "1h" },
];

type MinutePickerProps = {
    selected: number;
    onChange: (minutes: number) => void;
};

export function MinutePicker({ selected, onChange }: MinutePickerProps) {
    return (
        <div
            className="-ml-2.5 flex gap-1 font-mono text-sm"
            role="group"
            aria-label="Minutes"
        >
            {minuteOptions.map((option) => (
                <button
                    key={option.minutes}
                    type="button"
                    className={pillClass(option.minutes === selected)}
                    aria-pressed={option.minutes === selected}
                    onClick={() => onChange(option.minutes)}
                >
                    {option.label}
                </button>
            ))}
        </div>
    );
}
