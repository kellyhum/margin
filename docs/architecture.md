# architecture
> problem statement, user workflow, components

### problem
- my bookmarks bar has turned into a collection of "things that i want to read" rather than "things that i actually use and need to come back to frequently"
    - this meant that i now have a huge, *slightly overwhelming* list of links that i *haven't read*
        - these links are also oftentimes *unrelated* - e.g. when you go down a rabbithole and bounce between tech/career/life/etc, so one bookmark might be related to inference engineering and the next could be a blog post on how to stay in touch with long-distance friends

in summary, the core issue is that: saving a link doesn't mean i'll actually go back and read it, and it's difficult to organize a time to read it when the topics are unorganized

### primary solution goals
- make link saving very fast and low-friction -> e.g. copy/pasting a link or running a command
- automatically organize saved links for rediscovery -> e.g. inference engineering could first be under the "tech" umbrella, but if another link related to ai gets saved, the application could create a subcategory of "ai"
- no auth required. personal preference but i already have too many account logins -> something like magic links or local storage would be the ideal

### user workflows
- save links
    - - automatically categorize a newly saved link into either an existing collection or create a new one
- browse link archive
- get notified of links to read (email) -> links appear in their respective groups, and only the links past a custom # of days (e.g. default is 7 days) appear in the rollup
- mark a link as read -> still stays in its category but just strike-through-ed or something similar
- toggle cloud-sync on/off
    - once toggled on -> asks user for email -> sends magic link -> connection to db and email verification established

### architecture decisions
- how would rediscovery work?
    - email -> can do a simple layout, very common method of reaching people
    - notifications on native mac/windows -> notifs on mac would have to be a desktop app, potentially a different tech stack with swift
- save links
    - chrome extension -> works across mac/windows, still has the same 1-2 step clicks as the usual saving a bookmark normally in chrome
    - raycast -> i already use raycast, so it would be simple to just do a keyboard shortcut and have it autosave the link that's in my clipboard (making it secure could be a possibly interesting problem)
- autonomous collection creation
    - automatically organize into collections but also allow users to move links around manually and add collection descriptions (which are also used for embeddings)
 
### proposed tech stack
- react/ts (frontend)
- go (logic, organization, auth/magic links/etc)
- postgresql (database) - supabase
- python (ml embeddings) - fastapi, etc

### data entities
- archive
- link
    - reading status
- collection
- session (device/etc)

### mvp
- v0
    - save/retrieve links (v0.1)
    - add link reading status (v0.3)
    - group into collections (manual at this stage) (v0.2)
    
- v1
    - autocategorization
    - anonymous archives - on first visit, create an archive with a unique identifier and secret access token. this does NOT have cross device support (e.g. mac/windows are separate)
- v2
    - email magic links - cross-device sync
    - email rollups
 
### high level technical architecture
<img width="1059" height="447" alt="image" src="https://github.com/user-attachments/assets/b5159e46-4e64-4b48-abcc-59a32171f776" />

