import { useState } from "react";
import Section from "./components/Section";
import Link from "./components/Link";
import Footer from "./components/Footer";
import sampleData from "./sampleData.json";

type SavedLink = {
    id: string;
    title: string;
    url: string;
    daysWaiting: number;
    isRead: boolean;
};

type Collection = {
    id: string;
    title: string;
    description?: string;
    links: SavedLink[];
};

const App = () => {
    const [collections, setCollections] = useState<Collection[]>(sampleData);

    const toggleRead = (idToToggle: string) => {
        const updatedCollections = collections.map((collection) => {
            const updatedLinks = collection.links.map((link) => {
                if (link.id !== idToToggle) {
                    return link;
                }
                return { ...link, isRead: !link.isRead };
            });
            return { ...collection, links: updatedLinks };
        });

        setCollections(updatedCollections);
    };

    return (
        <main className="mx-auto flex min-h-screen max-w-190 flex-col gap-8 px-10 py-8">
            {collections.map((collection) => (
                <Section
                    key={collection.id}
                    title={collection.title}
                    linkCount={collection.links.length}
                    description={collection.description}
                >
                    {collection.links.map((link, i) => (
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
            ))}
            <Footer />
        </main>
    );
};

export default App;
