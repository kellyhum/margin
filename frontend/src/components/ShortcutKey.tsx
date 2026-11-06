const ShortcutKey = ({ children }: { children: string }) => (
    <kbd className="inline-flex h-5 min-w-5 items-center justify-center rounded-[5px] border border-b-2 border-[#E2E2DF] bg-[#FAFAF9] px-1.25 font-sans text-[11px] font-medium leading-none text-[#55555A]">
        {children}
    </kbd>
);

export default ShortcutKey;
