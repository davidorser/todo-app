# Roadmap

What may come next for the to-do app, roughly in the order it will be built. [CHANGELOG.md](CHANGELOG.md) has what is already done.

The long-run goal is one app for to-dos, notes, recipes, shopping lists and memory aids, built in small steps.

Sizes are rough guesses. Add new ideas at the end of **Later**. When something is finished, take it out here and describe it in the changelog.

## Next

| Feature | Size | Notes |
|---|---|---|
| History screens | Large | See who changed what, bring back deleted items, and undo a single change, including an edited title. The server has recorded every change since version 5. The owner can also delete something for good. |

## Soon

| Feature | Size | Notes |
|---|---|---|
| Recipes that fill the grocery list | Medium | One button copies the ingredients of WildCard Chili into Groceries. Still open: if two recipes both need onions, does Groceries show one line or two? |
| Looked-up facts for each item | Large | Each list can have a prompt in plain words, and an LLM uses it to fill in a short subtitle for every item. A movie list might say "give me rotten tomatoes scores", and a gift list "give me the lowest price on amazon, walmart, and bestbuy". Still open: which LLM service, what it may cost each month, how often the facts refresh, and which sites allow their scores or prices to be looked up. |
| Search | Small | Find an item in any list. **Find a list** only finds lists that are shared with you. |
| Speed up syncing with a database index | Small | Every sync looks for shared lists by reading every item of every person. An index works like a lookup table, so the server can go straight to the right rows. In a load test with 200 items per person, the number of people the server could handle at once with a 1-second response went from about 180 to 450. It is a small change to the database layout, and worth doing before inviting many people. |
| Example settings files | Small | An example `.env` and `users.txt` in the repository. |

## Later

| Feature | Size | Notes |
|---|---|---|
| Reminders | Large | The server has to send notifications, and iPhones allow them only after the app is [added to the Home Screen](https://webkit.org/blog/13878/web-push-for-web-apps-on-ios-and-ipados/). |
| Google Calendar events | Large | Items with a due date would show up in your calendar. |
| Clip a recipe from a web page | Large | Follows recipes. |
| Tags, several per item | Medium | Lists inside lists may turn out to be enough. Labels from Google Keep would become tags. Since version 12, **Import** stores them. |
| Bold, headings and other formatting | Medium | Would help with long notes. So would links that you can tap. |
| Photos on an item | Large | Needs file uploads, storage and offline handling. **Import** could then bring over the pictures from Google Keep. It has stored their names since version 12, but the pictures themselves are only in the zip file from Google. |
| Download your own data | Small | The server backup covers this for now. |
| Choose the list that opens first | Small | Set a home list for when you sign in on a new device. Today the app opens the list at the top. |
| More offline space | Medium | Browsers give the page about 5 million characters for its copy of your lists. About 9,000 short items take 3.5 million, and nearly twice that while they are being imported. Many long notes could fill it too. Since version 13 the page says when they don't fit. |
| Import Microsoft's own export file | Medium | Microsoft has [promised an export](https://office-watch.com/2026/microsoft-to-do-retirement/) before To Do ends on June 30, 2027, but not said in what format. It could bring over all lists at once. Until then, **Email list** does one at a time. |

## Not planned

| Feature | Why not |
|---|---|
| Voice notes with transcription | Phone keyboards can already dictate into the box. |
| Text from photos, barcode scanning | A lot of work for occasional use. |
| Add items by email | The app already opens quickly on a phone. |
| Coupons and product news | Depends on paid or changing outside services. |
| Alerts near a place | Google Keep dropped this in late 2025. |
| Public pages, posting to social media | Private by default is the better fit. |

Many of these ideas come from comparing the app with Google Keep and Springpad, a notes app that closed in 2014.
