# Roadmap

What may come next for the to-do app, roughly in the order it will be built. [CHANGELOG.md](CHANGELOG.md) has what is already done.

The long-run goal is one app for to-dos, notes, recipes, shopping lists and memory aids, built in small steps.

Sizes are rough guesses. Add new ideas at the end of **Later**. When something is finished, take it out here and describe it in the changelog.

## Next

In this order. The first two go into the next pull request together:

| Feature | Size | Notes |
|---|---|---|
| 1. Colors and icons for lists | Medium | Optional. Give a list a color and an icon, so that it is easy to spot among the others. |
| 2. Confirm before deleting | Small | Ask "are you sure?" before an item is deleted, so a stray tap doesn't remove it. |
| 3. Show the password | Small | A button that reveals the password as you type it. |
| 4. Sharing at any level | Medium | Today only top-level lists can be shared. Share any item with everything inside it, and let each person put it where they like among their own. |
| 5. Subtitles and due dates | Medium | The database already has room for both. Subtitles are a smaller second line that can be switched on for a list. **Import** could then read due dates too. |
| 6. History screens | Large | See who changed what, bring back deleted items, and undo a single change, including an edited title. The server has recorded every change since version 5. The owner can also delete something for good. |

## Soon

| Feature | Size | Notes |
|---|---|---|
| Recipes that fill the grocery list | Medium | One button copies the ingredients of WildCard Chili into Groceries. Still open: if two recipes both need onions, does Groceries show one line or two? |
| Looked-up facts for each item | Large | Each list can have a prompt in plain words, and an LLM uses it to fill in a short subtitle for every item. A movie list might say "give me rotten tomatoes scores", and a gift list "give me the lowest price on amazon, walmart, and bestbuy". Still open: which LLM service, what it may cost each month, how often the facts refresh, and which sites allow their scores or prices to be looked up. |
| Search | Small | Find an item in any list. **Find a list** only finds lists that are shared with you. |
| Example settings files | Small | An example `.env` and `users.txt` in the repository. |

## Later

| Feature | Size | Notes |
|---|---|---|
| Reminders | Large | Follows due dates. The server has to send notifications, and iPhones allow them only after the app is [added to the Home Screen](https://webkit.org/blog/13878/web-push-for-web-apps-on-ios-and-ipados/). |
| Google Calendar events | Large | Follows due dates. |
| Clip a recipe from a web page | Large | Follows recipes. |
| Tags, several per item | Medium | Lists inside lists may turn out to be enough. Labels from Google Keep would become tags. |
| Bold, headings and other formatting | Medium | Would help with long notes. So would links that you can tap. |
| Photos on an item | Large | Needs file uploads, storage and offline handling. **Import** could then bring over the pictures from Google Keep. |
| Download your own data | Small | The server backup covers this for now. |
| Choose the list that opens first | Small | Set a home list for when you sign in on a new device. Today the app opens the list at the top. |
| More offline space | Medium | Browsers give the page about 5 million characters for its copy of your lists. Many long notes could fill that. |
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
