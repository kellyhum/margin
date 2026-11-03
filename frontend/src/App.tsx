import { useState } from "react";
import Section from "./components/Section";
import Link from "./components/Link";

type SavedLink = {
    id: string;
    title: string;
    url: string;
    daysWaiting: number;
    isRead: boolean;
};

const initialLinks: SavedLink[] = [
    {
        id: "a1",
        title: "A practical guide to speculative decoding",
        url: "https://blog.example.com/speculative-decoding",
        daysWaiting: 14,
        isRead: false,
    },
    {
        id: "a2",
        title: "KV cache, explained with diagrams",
        url: "https://notes.example.org/kv-cache",
        daysWaiting: 5,
        isRead: false,
    },
    {
        id: "a3",
        title: "Inference engineering, from first principles",
        url: "https://example.com/inference-engineering",
        daysWaiting: 18,
        isRead: true,
    },
];

const App = () => {
    const [links, setLinks] = useState<SavedLink[]>(initialLinks);

    /** Flips one link between read and unread. */
    const toggleRead = (idToToggle: string) => {
        const updatedLinks = links.map((link) => {
            if (link.id !== idToToggle) {
                return link;
            }
            return { ...link, isRead: !link.isRead };
        });

        setLinks(updatedLinks);
    };

    return (
        <main className="mx-auto max-w-190 px-10 py-8">
            <Section
                title="tech / ai"
                linkCount={links.length}
                description="LLM inference, serving, and model internals."
            >
                {links.map((link, i) => (
                    <Link
                        key={link.id}
                        linkNum={i + 1}
                        linkDesc={link.title}
                        linkURL={link.url}
                        linkStatus={
                            link.isRead ? "read" : `${link.daysWaiting}d`
                        }
                        onMarkRead={() => toggleRead(link.id)}
                    />
                ))}
            </Section>
        </main>
    );
};

export default App;
