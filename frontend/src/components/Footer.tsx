import ShortcutKey from "./ShortcutKey";

const SHORTCUTS: Record<string, string> = {
    "J K": "move",
    "↵": "open",
    R: "mark read",
    M: "move to collection",
    U: "unread only",
    "?": "all shortcuts",
};

const Footer = () => {
    return (
        <footer className="mt-auto flex flex-wrap items-center gap-x-5 gap-y-2 border-t border-[#EDEDEB] pt-4 text-xs text-[#6B6B70]">
            {Object.entries(SHORTCUTS).map(([keys, action]) => (
                <span key={keys} className="flex items-center gap-1">
                    {keys.split(" ").map((key) => (
                        <ShortcutKey key={key}>{key}</ShortcutKey>
                    ))}
                    <span className="ml-0.5">{action}</span>
                </span>
            ))}
        </footer>
    );
};

export default Footer;
