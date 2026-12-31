# Import your lists

You can bring lists over from Microsoft To Do and Google Keep, or paste any text with one item on each line. Everything starts with **Import**, below **+ New list**. On a phone, press **‹ All lists** to see it.

| From | How | What comes along |
|---|---|---|
| [Microsoft To Do](#from-microsoft-to-do) | Copy and paste, one list at a time | Tasks, steps, notes, due dates and check marks |
| [Google Keep](#from-google-keep) | One zip file with everything | Checklists, notes, check marks and colors |
| [Anything else](#from-any-other-text) | Copy and paste, or a text file | Items, items inside others, and check marks |

Nothing changes in the app you import from. If an import isn't what you wanted, delete the new list and try again.

## From Microsoft To Do

[Microsoft is retiring To Do on June 30, 2027](https://office-watch.com/2026/microsoft-to-do-retirement/), so bring your lists over before then.

1. Open a list in Microsoft To Do on a computer.
2. Press the **...** button at the top right of the list, then **Email list**.

   ![The menu of a list in Microsoft To Do for Windows, with the "..." button and "Email list" marked](images/microsoft-todo-email-list.png)

3. Most list imports will be big enough you'll be prompted to load the list into the cut-n-paste buffer. For small imports, in the email, click in the text area, Select all Ctrl+A, and copy it with Ctrl+C.
4. In this ToDo app, press **Import** and paste the text into the big box. The name of the list fills itself in.
5. Check the line below the box, such as "This makes 88 items, 21 with a note."
6. Choose what happens [when items are checked off](#when-checked-off).
7. Press **Create list**.

**What it becomes**

* A task becomes an item, and its steps go inside it.
* A note stays with its task, with its line breaks.
* Completed tasks are checked off already.
* A step of several lines becomes one item for each line.
* A due date moves from the end of the title to **Due**. "Call mom - Due Tomorrow" becomes "Call mom", due tomorrow.
  * "Today" and "Tomorrow" count from the day you import, because the text doesn't say when it was made. So import a list on the day you copy it.
  * Dates such as "Fri, January 15, 2027" and "15 Jan" work too. Without a year, it is the closest one.
  * Any other date stays in the title, such as 1/5/2027 or one that isn't in English. You can set it in the settings of the item.
* The star for important tasks isn't read. If the email has it, it stays in the title.

## From Google Keep

Google packs all your notes into one zip file.

1. Go to [takeout.google.com](https://takeout.google.com) and sign in with the account that has your notes.
2. Press **Deselect all**. Then scroll down to **Keep** and check only that box.
3. Press **Next step** at the bottom. Leave the file type on zip.
4. Press **Create export**. Google sends you an email when the file is ready. That can take a few minutes, or sometimes days.
5. Download the zip file with the link in that email. The link works for about a week. You don't have to unpack the file.
6. In this app, press **Import** and choose the zip file. The page shows all your notes, each with a checkbox. Uncheck those that you don't want. The checkbox above them is for all notes at once.
7. Choose what happens [when items are checked off](#when-checked-off), and press **Create lists**.
8. A bar at the top shows how many items are saved on the server. Keep the page open until it is gone. If the connection fails, it goes on when the connection is back.

**What it becomes**

* Each checklist becomes a list, with its checked items checked off. If it has no name, it gets the date it was made.
* A text note that is written as a list becomes a list too. That is when more than half of its lines start with a dash, star, bullet, checkbox, or a number such as `2.`. A few lines with a star aren't enough, because those may be favorites.
* All other notes go together in one list, **Google Keep notes**. A note without a title gets its first line as the title. If there is only one such note, it has no list around it.
  * The text of such a note stays in one piece. If you want its lines as separate items, paste the text into the big box on the **Import** page.
* If that makes more than one list, they all go inside a list called **Google Keep**. To move one out, choose another place in its **Settings**. To undo the whole import, delete **Google Keep**.
* An item of several lines gets the first line as its title, and the rest as its note.
* Each list or note keeps its color, or the nearest one that this app has.
* The address of a web page that was saved with a note goes at the end of the note.
* Archived notes come along with the others.

**What stays behind**

* Pictures and labels. The app remembers the labels, the dates and the names of the pictures, but doesn't show them yet. Keep the zip file, because only that has the pictures themselves.
* The people you share a note with.
* Notes in the trash.
* Which items were inside others. Google's file doesn't say, so they all come in at the same level. You can move them afterwards with **Arrange**.

**To bring over only a few notes,** uncheck all of them with the checkbox at the top, and check the ones that you want. You can choose the same zip file again later for others. Unpacking the zip file and choosing some of the `.json` files in its `Keep` folder works too.

## From any other text

Paste the text into **Import**, or choose a text file (`.txt` or `.md`). Each line becomes an item:

```
# Camping trip
## Food
Marshmallows
[x] Coffee
## Gear
Tent
    Poles
    Pegs
```

| In the text | What it becomes |
|---|---|
| A line | An item. Empty lines are skipped |
| `# ` on the first line | The name of the list. Without it, the name of the file is used, or you type one |
| Spaces or a tab before a line | It goes inside the line above that is further to the left |
| `## ` | A heading: an item with no checkbox. The lines below it go inside, up to the next heading. `### ` goes inside `## `, and so on |
| `[x] ` | An item that is already checked off |
| `[ ] ` | An item with a checkbox, even in a list that you import without checkboxes |
| `- `, `* `, `+ ` or `• ` before an item | Left out |

This is a small part of Markdown, so lists from many other apps work as they are.

## When checked off

The last choice on the page is for all items of the import:

| Choice | Good for |
|---|---|
| **Keep Them** | Lists you use again, such as packing. Checked items move to **Done** |
| **Delete Them** | Groceries and to-dos. An item goes away when you check it off |
| **No Checkbox At All** | Names, steps and other lists to read. Items that were checked off already still get a checkbox |

The **Google Keep notes** list never has checkboxes. You can change all of this later in the **Settings** of each item.

## If something goes wrong

| The page says | What to do |
|---|---|
| "That is 1200 items, and one list can take 1000" | Import the list in two parts |
| "That is 30,000 items, and one import can take 25,000" | Uncheck some notes, and import those afterwards. Every line of a checklist counts as an item |
| "Too long: 12,499 characters", below a note from Google Keep | A note can have 10,000 characters. The others are imported without it. To get this one too, shorten it in Google Keep and export again, or split it up and paste the parts |
| "Check at least one note to import" | All notes from Google Keep are unchecked |
| "Your lists are too big for this browser to keep an offline copy" | Everything is saved on the server, and the app works as long as there is a connection. Without one, keep the page open until your changes are saved |
| "Line 12 is too long" | An item can have 500 characters. Split that line in the box |
| "The note of ... is too long" | A note can have 10,000 characters. Shorten it in the box |
| "There are no Google Keep notes in there" | Choose the zip file from Google Takeout, and check that **Keep** was selected there |
| "That zip file can't be read" | Unpack it, and choose the `.json` files in its `Keep` folder |
| "That file isn't plain text" | Open the document, copy its text, and paste it into the box |
