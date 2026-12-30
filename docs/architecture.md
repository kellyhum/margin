# architecture

> problem statement, user workflow, components

### problem

- my bookmarks bar has turned into a collection of "things that i want to read" rather than "things that i actually use and need to come back to frequently"
    - this meant that i now have a huge, _slightly overwhelming_ list of links that i _haven't read_
        - these links are also oftentimes _unrelated_ - e.g. when you go down a rabbithole and bounce between tech/career/life/etc, so one bookmark might be related to inference engineering and the next could be a blog post on how to stay in touch with long-distance friends
- i've been feeling like i need to be more productive with my downtime, rather than scrolling x/instagram/etc all the time. however, my downtime isn't in hourly chunks, but rather intervals of 5-10-20-30 minute chunks
- man i miss reading. long-form specifically, because it's been a few months since i've finished a book. or slowed down to read a substack

in summary, the core issue is that: saving a link doesn't mean i'll actually go back and read it, and while it's easy to find a time to read it, often times this is only 5-10-20 minutes

### primary solution goals

- make link saving very fast and low-friction -> <2 clicks
- "i have N min" -> get one link (or a few) that fits that time
- automatically sort what's objective (type, length, site) and ask one tap for what's personal (why i saved it)
- nothing gets deleted. the pile shrinks because i actually read it
- no auth required. personal preference but i already have too many account logins -> device keys + a recovery email
- upcoming picks work offline

### user workflows

- save links
    - laptop: chrome extension popup, or alt+shift+s to save the current tab, or cmd+v a link into the popup
    - iphone: share -> shortcut (iphones don't let web apps appear in the share sheet)
    - backend fetches the page, detects type (article/video/thread/pdf) and estimates minutes
    - one tap for a reason: learn / fun / work / someday (skip = someday)
- pick something to read
    - choose a time (5m / 10m / 25m / 1h), optionally "something light"
    - get one pick, or a few that fill the time ("24 of 25 min")
    - read / another (swap it) / done
- mark as read
    - done logs time spent -> stays in history, and recalibrates future estimates
- browse library
    - search first, then filters (type, reason, length, read/unread)
    - grouped by month, one row per link
    - read history, newest first
- link another device
    - scan a qr code or type a short code from a device that's already linked
- read offline
    - next ~20 picks are saved on the device; actions sync when back online

### architecture decisions

- time tracking (reading start/end time). context: atp in time, the link struct only has readat and createdat, no start time hence why i'm thinking about this problem rn
    - have the link struct in the db track starttime + endtime (curr only tracks endtime (readat))
        - easy to track across multiple devices bc saves to 1 central place
        - bc needs server u can't access it offline
            - but there's probably a workaround?
    - only frontend tracks time -> sends to backend once "done" is clicked
        - can't track across multiple devices b/c mac doesn't have access to the iphone starttime
        - but offline access bc storing in frontend and only push to backend when needed
    - outbox pattern? like the one used in messaging (used in intern project before)
        - essentially like have the link struct in the db track start/end time
        - to solve the offline access problem u could have an outbox where
            - if u mark a link as start/end -> it pushes a row to the outbox table
            - when ur back online the table pushes -> server
        - multidevice still works bc its still one source of truth (server)

- database setup
    - started with sqlite bc single file on disk/its a local app -> no config is needed
    - want to migrate to postgres b/c of the client/server db -> already handles concurrent writes from multiple connections, read/write, db specific authentication/security, etc
        - also more data type enforcement (e.g. sqlite lets u put an int into a string col)
    - for the local environment could keep sqlite and have postgres for prod -> only issue is that could have mismatches in postgres specific features
    - or could use postgres with docker locally + postgres supabase for prod -> would just have to docker compose to run the db setup locally
    - or could just use two databases in supabase for local + prod -> wouldn't be able to connect without wifi + accidental deletions could wipe actual data if sharing the same table (it shouldn't tho)
    - chose 2 bc consistency across local/prod + can run without wifi

### proposed tech stack

- react/ts (frontend)
- go (api, fetching/extracting pages, picker, device keys)
- sqlite

### mvp

- v0
    - save/retrieve links + type and minute estimates (v0.1)
    - "i have N min" picker with another/done (v0.2)
    - reading status + read history (v0.3)
- v1
    - chrome extension: popup, reasons, keyboard shortcuts
    - phone web app + android share + linking devices by qr code
    - offline picks
- v2
    - iphone shortcut + setup guide
    - library search and filters
    - estimates that learn your speed, "fill my time" mode
    - youtube/pdf support, import from bookmarks/pocket
    - raycast save, email rollup (maybe)

### more detailed architecture

- backend/
    - `POST /api/links` -> send link to db
    - `POST /api/links/{link_id}/done`
    - `GET /api/choose?min=X` -> chooses a link based on the time (query string filtering the api call)
    - `GET /api/links` -> list out links for library, has pagination too
- extension/
    - smth manifest.json (look into this later)
- frontend/
    - library
    - history
    - settings
    - iphone share link

### recovery email

> lost every device -> type ur email -> get a code -> type it in -> back in

- what counts as a device
    - laptop = the extension
    - phone = the website
- codes: work once, expire in minutes, only a few tries. logged instead of emailed until deploy

pieces

- piece 1: add an email (done)
    - u type an email in settings, then:
        - if u removed a device in the last day: the email isn't saved, try again a day after the removal
            - why: someone with unauthorized access to one of ur devices could remove another device, then add their own email right away
        - if u have 2+ devices: the email isn't saved until another device approves it (piece 4)
        - if u have 1 device: the email is saved as "not confirmed yet"
    - "saved" = only the email's hmac is stored, never the email itself
- piece 2: move the website into the extension on laptops (own branch)
    - library, history + settings become extension pages
    - the website stays for phones, using the same pages from `shared`
    - done when: settings opens inside the extension and shows 1 device
- piece 3: confirm the email
    - send a code -> type it into settings
    - done when: settings says "confirmed"
- piece 4: approve from another device
    - the other device shows "<device> wants to add <email>" + an approve button
    - keep the real email only until it's approved or expires
    - devices less than a day old can't approve
    - done when: add on the phone -> approve on the laptop -> code gets sent
- piece 5: ask for a recovery code
    - welcome screen: "recover with email"
    - same reply whether the email exists or not
    - done when: only a confirmed email gets a code
- piece 6: type the code -> back in
    - makes a new device + signs out all the others
    - done when: ur library is back, and the same code fails the second time
- piece 7: tell every device when the email changes
    - banner the next time margin opens
    - done when: add an email on the laptop -> banner on the phone
- piece 8: change or remove the email
    - needs a code sent to the current email
    - with a confirmed email, u can sign out of ur only device
    - done when: u can change it, remove it, and sign out of ur only device
- piece 9: ask for the email when starting fresh
    - so it's set before a device gets lost or stolen
    - done when: a new library asks for an email right away
