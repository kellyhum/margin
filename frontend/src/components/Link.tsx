import React from "react";
import { FiCheck } from "react-icons/fi";

type LinkProps = {
    linkNum: number;
    linkDesc: string;
    linkURL: string;
    linkStatus: string;
    onMarkRead?: () => void;
    onMoveTo?: () => void;
};

const REMINDER_DAYS = 7;

/** "https://blog.example.com/post" → "blog.example.com" */
const getDomain = (url: string): string => {
    try {
        return new URL(url).hostname;
    } catch {
        return url;
    }
};

const ShortcutKey = ({ children }: { children: React.ReactNode }) => (
    <kbd className="inline-flex h-5 min-w-5 items-center justify-center rounded-[5px] border border-b-2 border-[#E2E2DF] bg-[#FAFAF9] px-1.25 font-sans text-[11px] font-medium leading-none text-[#55555A]">
        {children}
    </kbd>
);

/** shared styling for open / mark read / move to buttons */
const hoverButtonStyles =
    "flex h-8 items-center gap-1.5 rounded-md px-2 text-[13px] text-[#18181B] hover:bg-[#EDEDEB] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[#2F6B4F]";

const Link = ({
    linkNum,
    linkDesc,
    linkURL,
    linkStatus,
    onMarkRead,
    onMoveTo,
}: LinkProps) => {
    const isRead = linkStatus === "read";
    const isOverdue = parseInt(linkStatus, 10) >= REMINDER_DAYS;

    return (
        <div className="group flex min-h-13 items-center gap-3 rounded-lg px-2 tabular-nums hover:bg-[#F6F6F4] has-focus-visible:bg-[#F6F6F4]">
            <span className="w-5 flex-none text-xs text-[#707075]">
                {isRead ? (
                    <FiCheck
                        aria-label="Read"
                        className="text-[#2F6B4F]"
                        size={14}
                        strokeWidth={2.5}
                    />
                ) : (
                    String(linkNum).padStart(2, "0")
                )}
            </span>

            <div className="flex min-w-0 flex-1 flex-col">
                <a
                    href={linkURL}
                    target="_blank"
                    rel="noopener noreferrer"
                    className={`max-w-full self-start truncate text-sm font-medium decoration-[1.5px] underline-offset-4 focus-visible:outline-none ${
                        isRead
                            ? "text-[#707075] line-through"
                            : "text-[#18181B] decoration-[#A9C4B5] group-hover:underline group-has-focus-visible:underline"
                    }`}
                >
                    {linkDesc}
                </a>
                <span className="truncate text-xs text-[#6B6B70]">
                    {getDomain(linkURL)}
                </span>
            </div>

            {/* on hover/focus: actions */}
            <span
                className={`flex-none text-xs group-hover:hidden group-has-focus-visible:hidden ${
                    isOverdue ? "text-[#A1461F]" : "text-[#6B6B70]"
                }`}
            >
                {linkStatus}
            </span>

            <div className="hidden flex-none items-center gap-1 group-hover:flex group-has-focus-visible:flex">
                <a
                    href={linkURL}
                    target="_blank"
                    rel="noopener noreferrer"
                    className={hoverButtonStyles}
                >
                    Open <ShortcutKey>↵</ShortcutKey>
                </a>
                <button
                    type="button"
                    onClick={onMarkRead}
                    className={hoverButtonStyles}
                >
                    {isRead ? "Mark unread" : "Mark read"}{" "}
                    <ShortcutKey>R</ShortcutKey>
                </button>
                <button
                    type="button"
                    onClick={onMoveTo}
                    className={hoverButtonStyles}
                >
                    Move to… <ShortcutKey>M</ShortcutKey>
                </button>
            </div>
        </div>
    );
};

export default Link;
