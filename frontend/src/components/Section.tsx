import type { ReactNode } from "react";

type SectionProps = {
    title: string;
    linkCount: number;
    description?: string;
    children: ReactNode;
};

const Section = ({ title, linkCount, description, children }: SectionProps) => {
    const slashIndex = title.lastIndexOf("/");
    const parentPath = slashIndex === -1 ? "" : title.slice(0, slashIndex + 1);
    const name = title.slice(slashIndex + 1).trim();

    return (
        <section className="flex flex-col gap-1">
            <header className="flex items-baseline gap-2.5 border-b border-[#EDEDEB] px-2 pb-2">
                <h2 className="text-sm font-semibold text-[#18181B]">
                    {parentPath && (
                        <span className="font-medium text-[#6B6B70]">
                            {parentPath}{" "}
                        </span>
                    )}
                    {name}
                </h2>
                <span className="text-xs tabular-nums text-[#6B6B70]">
                    {linkCount} {linkCount === 1 ? "link" : "links"}
                </span>
            </header>

            {description && (
                <p className="mx-2 mb-0.5 mt-1.5 text-[13px] text-[#6B6B70]">
                    {description}
                </p>
            )}

            {children}
        </section>
    );
};

export default Section;
