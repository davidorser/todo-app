# How the to-do app works

This is a tour of the code for someone who knows C or C++ but is new to Go and JavaScript. Read it with the files open. Names in `code font` are things you can search for.

## The big picture

There are two programs:

- **The server** is written in Go and runs on your Linux machine. It hands out the web page, checks passwords and keeps the database.
- **The page** is written in JavaScript and runs inside each visitor's browser. It draws the lists and reacts to clicks.

They share no memory. They talk only by sending text messages called requests and replies, in a format called JSON.

If you think in FIRST Robotics terms, the page is like the driver station and the server is like the robot. Neither one has a `loop()` that you write, though. Setup code says "when this happens, call that function", and then the program waits. The loop exists, but the browser and Go's web library run it for you.

| File | What it does |
|---|---|
| `main.go` | Starts and stops the server, and handles the command line |
| `server.go` | One function for each kind of request |
| `live.go` | Tells every open page at once that something changed |
| `store.go` | Opens the database, and keeps accounts and sign-ins |
| `items.go` | Saves and reads items, and holds the rules for who may change what |
| `notes.go` | Changes a note line by line, so that two people can work on it at once |
| `sharing.go` | Shares lists, and finds them |
| `upgrades.go` | The layout of the database, and the steps from each version to the next |
| `people.go` | Reads `users.txt` |
| `password.go` | Scrambles and checks passwords |
| `web/index.html`, `web/style.css` | The page's parts, and how they look |
| `web/app.js` | Everything the page does |
| `web/sw.js` | Lets the page open offline. The hardest file here, so leave it for last |

## Follow one click

You type "Milk" and press Add. This is what runs:

1. **`app.js`, near the end:** the `submit` listener on `add-form` runs. It makes an object with `newItem(...)`, adds it to `state.items` and calls `dataChanged()`.
2. **`dataChanged()`** saves a copy in the browser, redraws the page, and asks for a sync 0.3 seconds later.
3. **`sync()`** collects the fields that changed, from the `unsent` bag of each item, and sends them with `ask('sync', ...)`.
4. **`server.go`, `sync`:** Go's web library calls this function because `newHandler` connected it to `/api/sync`. It checks who you are and that the changes are valid.
5. **`items.go`, `sync`:** `saveItem` checks each change, writes it in the history and saves the item. Then `newerItems` finds everything the browser hasn't seen yet.
6. **Back in `app.js`,** `mergeReply()` empties the `unsent` bags and adds what came from your other devices. Then `render()` redraws.

Other devices hear about it at once, see [How changes reach everyone](#how-changes-reach-everyone).

## Go, using this code

### Structs and methods

Go has no classes. It has structs, like C, and functions that can be attached to them:

```go
type store struct {
	db *sql.DB
}

func (s *store) removeSession(token string) error {
```

The `(s *store)` before the name attaches the function. Inside it, `s` does the job of `this`, but you always write it out: `s.db`. In C you would write `removeSession(store *s, const char *token)`, and it means the same thing.

There are no constructors. An ordinary function such as `openStore` fills in the struct and returns it. There is no inheritance, and this app doesn't miss it.

The structs worth knowing:

| Struct | File | What it is |
|---|---|---|
| `server` | `server.go` | What the request functions share: the database, the list of people, the count of wrong passwords |
| `store` | `store.go` | The open database |
| `bell` | `live.go` | The open pages that want to hear about changes |
| `item` | `items.go` | A to-do, a list, or anything else on a line. Its `Parent` field says which item it is inside |
| `news` | `items.go` | What `sync` returns: the items a browser hasn't seen |
| `step` | `items.go` | One item on the way up from an item to the top |
| `noteEdit` | `notes.go` | Some lines of a note, before and after a change |
| `sharedWith` | `sharing.go` | One person an item is shared with |
| `foundList` | `sharing.go` | One search result, for "Find a list" |
| `user` | `store.go` | One account in the database |
| `person` | `people.go` | One line of `users.txt` |
| `people` | `people.go` | All of `users.txt` |
| `signInRequest`, `syncReply` and similar | `server.go` | The shape of one message |

### Pointers without the danger

`*` and `&` mean what they do in C, with three changes. You use `.` even through a pointer, never `->`. There is no pointer arithmetic. You never call `free`, because Go finds unused memory and reclaims it, so returning `&server{...}` from a function is safe.

### Capital letters

A name that starts with a capital letter can be used by other packages. A lower-case name is private to this program. That is why `item` has fields such as `Title`: the JSON library is another package and has to see them. The text in backquotes gives the name to use in JSON:

```go
Title string `json:"title"`
```

### Declaring variables

`:=` makes a new variable and works out its type. `=` changes one that exists. Types are still fixed, as in C.

### Errors are return values

Functions can return several values, and Go uses this in place of exceptions:

```go
account, err := s.store.userByName(name)
if err != nil {
```

You will see `if err != nil` everywhere. `nil` is Go's `NULL`, and here it means "no error". An underscore, as in `kind, _, _ :=`, ignores a value you don't need.

### `defer`

`defer f.mu.Unlock()` runs when the function ends, whichever `return` it takes. It does the job of a C++ destructor, but you ask for it on the line.

### Slices and maps

`[]item` is a slice: an array that can grow and knows its length, close to `std::vector<item>`. `map[string]int` is close to `std::unordered_map<std::string, int>`.

`for _, change := range changes` visits each element. The value ignored by the underscore is the index.

A slice is really a small struct: a pointer to the data and a length. Copying a struct with `after := before` copies that pointer and not the data, just as it would for a `char *` in C. `withChange` in `items.go` has to look out for this.

### `nil` for "not sent"

An `int` or a `string` in Go always has a value, so `""` can mean "set it to empty" or "nobody mentioned it". Where the difference matters, the code uses a pointer. In `saveItem`, `Parent *string` is `nil` if the browser didn't send that field.

`withChange` uses another way. It copies the item, then lets the JSON library write over the copy. The library only touches the fields that are in the JSON, so all others keep their old value.

### Many requests at once

Go's web library runs each request in its own goroutine, which is like a very cheap thread. Two requests can therefore run the same function at the same moment. That is why `failures` and `people` have a `sync.Mutex`: only one goroutine can hold the lock, so the others wait their turn. SQLite looks after its own data.

`main.go` also uses channels, in `serve`. A channel passes a value from one goroutine to another. `select` waits until one of several channels has something. `live.go` uses both to wake up the goroutines that look after the open pages.

## JavaScript, using this code

### Variables have no types

`const` makes a name you can't point at something else. `let` makes one you can. Neither says a type, and nothing checks for you: a misspelled field name gives you the value `undefined`, not an error. This will be the biggest change from C++.

### Objects are bags of named values

You don't declare a struct first. You write one:

```js
return { user: '', rev: 0, items: [] };
```

This app uses objects only as plain structs, and defines no classes. There are two shapes to know. `state` is everything the page remembers, described at its declaration. An item is what `blankItem` returns, with the same fields as Go's `item` plus `unsent`. A list is an item too.

An object can hold another object. Every item has `unsent: {}`, a bag for the fields that the server doesn't have yet.

Because the names are only looked up while the program runs, code can handle fields without knowing which ones. This is all it takes to change an item:

```js
function change(item, fields) {
  Object.assign(item, fields);
  Object.assign(item.unsent, fields);
}
```

(The real one also remembers the old text of a note, see [Two people, one note](#two-people-one-note).)

`Object.assign` copies every field of the second object into the first. So `change(item, { title: 'Oat milk' })` sets the title, and also puts it in the bag to send. `for (const name in fields)` visits the names, and `item[name]` is the field with that name. C++ has nothing like it, because field names are gone after compiling. Go's nearest thing is a `map`, which is what `fieldsOf` in `items.go` makes.

A variable holds a reference to an object, like a pointer. After `const item = findItem(id)`, changing `item.title` changes the item in `state.items`. That is why `copyOf` exists: `const b = a` would give two names for one object, but `{ ...a }` makes a new object with the same fields. C++ is the other way around, because `Item b = a;` already copies a struct.

### `===`

Always use `===` and `!==`. The two-character `==` converts types first, so `0 == ''` is true.

An empty string, `0`, `null` and `undefined` all count as false. The code relies on this: `if (item.doneAt)` means "if it has a time", because an item that isn't done has `0` there.

### Functions are values

Like a function pointer in C, a function can be passed to another function. The arrow form writes a small one in place:

```js
state.items.find((item) => item.id === id)
```

Read it as "find the item for which `item.id === id`". Unlike a C function pointer, it can use variables from around it, such as `id` here. This is how each row's delete button in `makeRow` remembers which item it belongs to.

### `filter`, `map` and `find` instead of loops

These are built into every array and take a function, a bit like the ones in C++'s `<algorithm>`. `doneItems` uses `filter`, and `itemsById` uses `map`. This finds the checked items on the list that is showing:

```js
return itemsIn(state.current).filter((item) => item.doneAt);
```

`filter` returns a new array with only the elements for which the function is true. `map` returns a new array with the function's result for each element. Neither changes the original.

### `Map`, for finding things fast

Searching an array looks at every item until it finds the right one. That is fine once, but not inside a loop over thousands. `itemsById` builds a `Map`, which is like `std::unordered_map`: `byId.get(id)` goes straight to the item. The values are references, so nothing is copied. `findItem` keeps such a `Map` from one call to the next, and makes a new one when the array has changed. With 9,000 items, that made a long list draw about 20 times faster.

### Events, not a loop

`$('undo').addEventListener('click', ...)` is like attaching an interrupt handler, but gentler: JavaScript runs one function at a time and never breaks into the middle of one. So the page needs no mutex.

The catch is that a function that runs for a long time freezes the page. There is no `delay()`. `setTimeout(sync, 300)` means "call `sync` in 300 ms", and it returns at once.

### `async` and `await`

A reply from the server can take seconds. `await` pauses this one function until the reply arrives and lets everything else keep running. Things can change during the pause, so `sync` checks `state.user` again afterwards. If you forget that, you get the same sort of bug as with a shared variable in an interrupt.

### `$` is just a function

`$` is a legal name in JavaScript. This one is defined near the top of `app.js`, and finds a part of the page by the `id` it has in `index.html`.

### One rule for this file

To change what's on the screen, change `state` and call `render()`. Don't edit the lists on the page directly. The page and the data then can't disagree.

## One page, two layouts

A phone shows either all your lists or one of them. A computer shows both side by side. There is only one page for this, and most of the work is done by `style.css`.

`index.html` has two boxes inside `<main>`: `lists` and `content`. A **media query** in `style.css` is an `if` on the size of the window:

```css
@media (max-width: 47.99rem) {
  main:not(.choosing) #lists { display: none; }
  main.choosing #content { display: none; }
}
```

Read it as "if the window is narrow, hide `lists`, unless `<main>` has the class `choosing`, and then hide `content`". A `rem` is the browser's normal text size, usually 16 pixels, so the limit is about 768 pixels.

`#ifdef` in C also picks between two versions, but once, when you compile. The browser checks a media query all the time, so turning a phone sideways can switch the layout without any JavaScript.

A CSS **class** has nothing to do with a C++ class. It is only a label on a part of the page that `style.css` can look for. `render` puts this one on or takes it off:

```js
document.querySelector('main').classList.toggle('choosing', signedIn && choosingList);
```

`choosingList` is an ordinary true or false variable. `chooseList` sets it when you press "All lists", and `showItem` clears it when you pick one. On a wide screen the class makes no difference, because no rule there mentions it.

When two CSS rules disagree, the more specific one wins. `#go-up` shows the button above the title, and `#go-up.to-lists` hides it on wide screens when it leads to the lists that are on the left already. If two rules are equally specific, the later one in the file wins.

## Everything is an item

There is only one kind of thing in this app. A to-do is an item. A list is an item with other items inside it. At the very top, each person has one item called Home, which holds their lists. The page calls it "All lists".

So the data is a tree. In C you might give each node pointers to its children. Here each item has only the id of the one it is inside, in `parent`, and the children are found by looking for that id:

```
Home
├── Groceries
│   ├── Milk
│   └── Eggs
└── Packing
    └── Socks
```

Items can go inside items inside items, up to 50 deep.

**From parent ids to a tree.** Searching all items for each parent would be slow with thousands of them. So `buildTree` in `app.js` goes through the items once and sorts them into a `Map`, from each parent's id to an array of its children. `render` does this once and passes the result to the functions that draw. Nothing keeps it for later, so it can't be out of date.

**Recursion.** Functions that work on a whole branch call themselves for each child, just as in C. `addRows` draws a row for each item, then calls itself for what is inside an unfolded one, with `depth` one higher. `countToDo` and `branchOf` work the same way.

**Going up** is a loop. `pathUp` follows `parent` until it reaches Home, or until something that someone else shared with you, because where you keep that is your own business. `isWithin` goes on past that point, and is there to stop you from moving two lists into each other. Most questions about permission are about that path. `isMine` for any item on it means that you may do anything with the first one.

**Checking something off** is decided by `whenDone`, which every item has:

| `whenDone` | What checking it off does |
|---|---|
| `delete` | Deletes it, as for groceries |
| `done` | Keeps it, under Done |
| `none` | Nothing. It has a dot in place of a checkbox |

An item also has `newItems`, the `whenDone` that new items inside it start with. `toggleItem` in `app.js` does the rest.

**Color and icon.** `color` is a word such as `red`, and `icon` is an emoji, which is ordinary text. `makeBadge` puts the word on the page as `data-color="red"`, and `style.css` has a rule for each: `[data-color="red"] { background: #d65a4f; }`. So the data says which color, and only the style sheet knows what it looks like. The choices in the settings are radio buttons, made by `makeChoices`. `chosen` finds the one that is on with `input[name="color"]:checked`, the same kind of pattern that CSS uses.

**Due dates** are text, `2027-01-15` or `2027-01-15T17:30`, with no time zone. If something is due at 5:30 PM, then it is due at 5:30 PM wherever your phone is. Beware of `new Date('2027-01-15')`: JavaScript reads a date without a time as midnight in London, which in America is still the day before. `dueTime` adds a time to avoid that.

A `note` is one long text, with `\n` for each new line as in C. HTML treats a line break like a space, so `style.css` has `white-space: pre-wrap` for the note, which means "show it as it is typed". The page puts the text there with `textContent`, never as HTML. Otherwise a note with `<script>` in it could run as a program in the browser of everyone on the list.

## Two people, one note

For most fields, the last change wins. For a long note that would be bad: if you fix a line at the top while someone else adds one at the bottom, one of you would lose your work. So the page sends only the lines that changed. It is the same idea as `diff` and `patch`, or merging in git.

Say the note is `gin`, `lime`, `ice`, and you change `lime` to `lemon`. `noteEdit` in `app.js` compares the two texts and sends this:

```json
{ "at": 1, "old": ["gin", "lime", "ice"], "new": ["gin", "lemon", "ice"] }
```

It skips lines from the start while they are equal, and then from the end. What is left in the middle is the change, plus one equal line on each side, so that the server can find the place. At the very start or end of the note there is no such line, so `"\n"` stands in for it.

`applyTo` in `notes.go` then makes the change in the note as it is now:

1. **It finds the old lines,** even if they have moved up or down, and puts the new ones in their place.
2. **It finds the new lines there already.** The browser sent the change twice, because the first reply got lost. Nothing to do.
3. **It finds neither,** because someone else changed the same lines. It keeps both versions, one below the other.

It has two limits. If a note repeats the same three lines, and someone else moved them at that moment, the change can land on the wrong copy. And if two changes together make a note longer than 10,000 characters, the server refuses the second one.

To compare, the page needs the note from before your change. `change` keeps it in `item.noteBefore` until the server has the new one, which also works if you were offline for a day.

Two things in this Go code are new. `slices.Concat(lines[:at], with, lines[at+count:])` joins three slices into a new one, where C would need a `malloc` and three `memcpy`. And `replace` is a function inside a function. It can use `lines` from the function around it, like a C++ lambda that starts with `[&]`.

## Moving an item

A mouse can drag any row. A finger needs the handles that **Arrange** shows, because anywhere else it scrolls the page. All of this is in `app.js`.

- **Following the mouse or finger.** The browser sends `pointerdown`, then many `pointermove` events, then `pointerup`. `makeDraggable` listens for the first one on each row. `moveDrag` and `endDrag` listen on the whole `document`, because by then the pointer can be anywhere.
- **Click or drag?** Both start with the button going down. `drag.moved` stays `false` until the mouse has moved 6 pixels, much like debouncing a switch.
- **One variable holds the state.** `drag` is `null` when nothing is being dragged. A state machine on a robot would do the same with an `enum`. During a drag, `sync` doesn't redraw, because that would replace the row that is being dragged. `isBusy` checks this, and also whether someone is editing a title or pressing a button.
- **Finding the place.** `markPlace` asks the browser which row is under the pointer. The top quarter of a row means above it, the bottom quarter means below it, and the middle means inside it. `placeItem` works out the new `parent` and `position`. Positions are fractions, so an item between 3 and 4 gets 3.5 and no other item has to change. Every number in JavaScript is a C `double`, so this could only run out after about 50 moves into the same gap.

`mayMove` first checks two things: an item can't go inside itself, and only its owner can take something out of a shared list. Something that was shared with you can go anywhere among your own lists. The server checks all of this again, in `mayChange` and `placeShared`.

## Importing a list

**Import** turns text into items. All of it runs in the page, in `app.js`. The server isn't involved: it gets the new items through `sync`, as if you had typed them one by one very quickly.

1. **`readImportFiles`** looks at the files you choose. For a text file, `readTextFile` puts its text in the box. Files from Google Keep go [another way](#reading-a-zip-file-from-google-keep). `await file.text()` is like `fopen` and `fread` in one call. A page can only read a file that you picked yourself.
2. **`readList`** goes through the text and returns an array with one object for each item. It changes nothing, so `importChanged` can run it at every key press to count the items.
3. **`addImported`** makes the real items when you press **Create list**.

**A stack finds what each line is inside.** Every line has a `depth`, which says how far to the right it starts. `above` holds the lines that the next one could be inside. For each new line, the ones that aren't further to the left are taken off, and whatever is then on top is the parent:

| Line | `above` before it | Taken off | Inside |
|---|---|---|---|
| `Tent` | empty | | the list itself |
| `    Poles` | Tent | | Tent |
| `    Pegs` | Tent, Poles | Poles | Tent |
| `Stove` | Tent, Pegs | Pegs, Tent | the list itself |

JavaScript has no separate stack type. Any array can do it, with `push` and `pop`. C++ has `std::stack` for the same job.

Headings use the same code. `##` gets depth 2 and `###` gets 3, while ordinary lines start at 10. So a line is always inside the heading above it, and a new heading ends the one before.

**Lists from Microsoft To Do** look different, so `readList` hands them to `readMicrosoftList`. It needs no stack, because a task has only one level of steps: it remembers the last task, and everything up to the next one belongs to it, either as a step or as part of its note. This is a small state machine. `task` and `inStep` say where in the text it is, and each line can change them.

The due date is part of the title there, as in "Call mom - Due Tomorrow". `readDue` takes it off and puts it in the line's `more`, and `addImported` copies all the fields in `more` to the new item. `readDay` reads the other dates. JavaScript could do that by itself with `new Date('Fri, January 15')`, but it guesses: without a year, Chrome takes 2001. So `readDay` only takes what it knows, and `readDue` leaves everything else in the title, where you can see it. First it takes out `INVISIBLE` characters. Text that looks the same on the screen can have some of these in it, and then no pattern fits. If a pattern fails for no visible reason, look at the codes of the characters: `[...title].map((c) => c.codePointAt(0).toString(16))`.

**Regular expressions** are patterns for text, written between slashes. In C you would compare one character after another. `readLine` uses this one to find a heading:

```js
const hashes = line.title.match(/^(#{1,6})\s+/);
```

Read it as "at the start (`^`), one to six `#`, then one or more spaces (`\s+`)". The result is `null` if the text doesn't fit. Otherwise it is an array: `hashes[0]` is everything that fitted, and `hashes[1]` is the part in round brackets, so its length is the level of the heading. PHP's `preg_match` and Python's `re` use nearly the same patterns.

## Reading a zip file from Google Keep

Google gives you a zip file with one small `.json` file for each note. This is the part of the page that looks most like C.

1. **`unzip`** finds the `.json` files in the zip file and returns their text.
2. **`keepNotes`** turns each text into an object with `JSON.parse`, and leaves out what isn't a note from Keep. After that, `note.title` just works. JavaScript needs no struct for it, because JSON is JavaScript's own way to write an object.
3. **`readKeep`** finds out what each note can become, and `showKeepNotes` makes a row with a checkbox for each. A checkbox changes `isChosen` of its note, and `describeKeep` then counts again. `keepLists` makes the lists from the notes that are checked. They have the same `lines` as those from `readList`, so `addImported` can make the items of both.
4. **`readWrittenList`** decides whether a text note is really a list. It counts the lines that start with a mark, such as a dash or star, and compares that with all lines. The pattern `ITEM_MARK` has a `u` at the end, which allows `\p{L}`: any letter, in any alphabet.

**A zip file is read from its end.** The last record, 22 bytes long, says where the table of contents starts. Each entry in that table says where its file starts and how big it is. In C you would `fseek` to the end, read into a struct, and `fseek` again. `readBytes` is the `fseek` and `fread` here: `file.slice(start, end)` only says which part you mean, and `arrayBuffer()` reads it. So the pictures in the zip file never get into memory. JavaScript has no structs or pointers, so a `DataView` takes the numbers out, with a position in bytes:

```js
const count = last.getUint16(end + 10, true);
```

This is like `*(uint16_t *)(last + end + 10)`. The `true` means that the lowest byte comes first, as on a PC. Reading outside the file is an error here and not a crash, and `unzip` uses that: if there is no last record, it runs off the start, and `readImportFiles` catches the error.

**What the page can't show yet** isn't thrown away. `keepFields` puts the labels, dates and names of pictures in the item's `extra`, where a later version can find them. Colors and web addresses are used right away.

**The files in it are compressed.** The browser has the code for that already. `pipeThrough` sends the bytes through a `DecompressionStream`, like `|` between two commands in a shell.

**The progress bar while reading** needs no thread. At every `await`, the function stops until the data is there, and meanwhile the browser can draw the page and handle clicks. So `unzip` only has to call `showProgress(i, count)` before each file. That is a function it got as an argument, like a function pointer in C. `(done, total) => { ... }` makes one without a name, like a lambda in C++, and it can use the variables around it.

Clicks during an `await` have a catch: you can press **Cancel** or choose another file while the first one is still being read. So `readImportFiles` takes a number from `importReading` when it starts. If that has changed when the reading is done, the result is thrown away.

**The bar at the top** comes after that, while `sync` sends the new items, at most 200 in each request. `showSending` counts the items that still have something in `unsent`, and remembers the highest count as the total. `<progress>` is a normal part of HTML: set `max` and `value`, and the browser draws it.

**`map` and `filter`** come up in `readKeep`. `map` makes a new array by calling a function for each element, and `filter` makes one with only the elements for which the function gives something true. In Python, both together are `[f(x) for x in list if ok(x)]`.

## How the items are stored

The database has three tables for this. `upgradeToVersion5` in `upgrades.go` makes them, and `upgradeToVersion6` adds two columns:

- **`items`** has one row for each item, as it is now.
- **`shares`** has one row for each pair of a person and an item that is shared with them.
- **`changes`** is the history. It has one row for each change, and rows are only ever added.

A `JOIN` puts two tables side by side. This one, from `readItem`, matches each item with the row in `users` for its owner, to get the owner's name:

```sql
SELECT title, users.name FROM items JOIN users ON users.id = owner WHERE items.id = ?
```

The `?` is filled in by the database library. Never paste text into SQL yourself, because text from a visitor could then change the command.

**Walking down the tree.** SQL has no loops, but `WITH RECURSIVE` comes close. It starts with some rows, then repeats a second query on whatever it found last, until nothing new turns up. This finds everything inside one item, however deep:

```sql
WITH RECURSIVE inside(id) AS (
	SELECT id FROM items WHERE parent = ?
	UNION
	SELECT items.id FROM items JOIN inside ON items.parent = inside.id)
```

`newerItems` does this from everything shared with a person. Going up is simpler, because each item has only one parent. `pathUp` is an ordinary loop, like following `node->parent` until it is `NULL`.

**Changing the layout.** The database remembers its version number. `upgrades` is a slice with one step for each version, and `migrate` runs the ones this database hasn't had, after saving a copy next to it. `upgrades[version:]` means "from number `version` to the end". It is all one transaction (`tx`), which means either every step happens or none does.

## The history

Every change gets the next number, and `recordAndWrite` in `items.go` writes one row for it: who made it, when, and the fields that changed, before and after. Renaming Milk gives a row like this:

| number | item_id | user_id | before | after |
|---|---|---|---|---|
| 42 | `lq3x-8fk2` | 1 | `{"title":"Milk"}` | `{"title":"Oat milk"}` |

It is like `git log`, with one small commit for each change. The page can't show it yet. It is recorded already because changes that weren't written down can't be found later.

Of a changed note, the row has only the lines that changed, and where they start: `{"note":{"at":1,"lines":["gin","lime","ice"]}}`. Otherwise, fixing one word in a long recipe would store the whole recipe twice.

This also means that deleting something on the page doesn't erase its text from the server.

Items have their own row with their current state, so nobody has to replay the history. A browser that was away for a month gets each item once, as it is now.

## How sharing works

A row in `shares` gives a person one item, with everything inside it. It has a `role`:

| Role | Who | What it means |
|---|---|---|
| `owner` | Everyone, on their own Home | They have everything inside it |
| `invited` | It was shared with them | They can find it. It isn't on their page yet |
| `member` | They found it and pressed Add | It is on their page |

Follow it in `sharing.go`. `share` adds an `invited` row, `find` searches, `add` turns `invited` into `member`, and `unshare` deletes the row.

Most of these start with `pathUp`, which returns the way from an item up to its Home. `canSee` then asks whether this person has a role anywhere on that way. If they do, the item is theirs to use.

**Who may do what.** `mayChange` in `items.go` and `unshare` in `sharing.go` hold the rules:

- Everyone on a list can add, change, check off and delete what is on it, and share the list with more people.
- Only its owner can rename the list, delete it or change its settings, such as its color.
- The owner can take anyone off. Others can take off the people they added, and themselves.

**Sharing a part.** Any item can be shared, and nothing in `share` asks how deep it is. `canSee` looks at the way up from an item, so sharing House shows someone all that is in it, but sharing Paint, which is inside House, shows them nothing of House.

**Where you keep it.** Something shared with you has two places: the real one, among its owner's items, and the one you gave it, in your row in `shares`. `newerItems` sends you the second. What if you keep David's Paint inside your list Chores, and Chores is deleted? Paint isn't deleted, but now there is no way to it. So for each of these, `leadsHome` walks up from the place where you keep it. If that doesn't end at your Home, the server says that it is in your Home. `for range 2 * maxDepth` repeats that many times without a counter, like `for (int i = 0; i < n; i++)` when you don't need `i`. The limit matters, because two lists that were moved into each other would go around forever.

**Names and codes.** A list has three things that identify it:

- **`title`** is for people. Two lists may have the same one.
- **`code`** is also for people, but always unique. `newCode` picks letters and digits at random and checks that no item has them. The database has a second guard, `UNIQUE`: SQLite itself refuses to store the same code twice. A list gets its code when it is first shared.
- **`id`** is for the program. You never see it on the page.

A code is not a password. `find` starts from the searcher's own rows in `shares`, so it can't return a list that isn't shared with them, whatever they type.

**Taking someone off a list.** Their browser has a copy, and it won't hear about a list they're no longer on. So the server writes a number in `start_over` for that person. At the next sync, a browser that is older than that number gets everything again, marked `full`, and `mergeReply` forgets whatever isn't in it.

**Two people changing the same item.** A browser sends only the fields that changed. If one person renames an item while another checks it off, both changes stay. If both change the same field, the last one to reach the server wins, and the other is still in the history.

## How changes reach everyone

A web server can't call a browser. It can only answer. So the page asks a question, `/api/live`, that the server never finishes answering. The connection stays open, and the server adds a line to its answer whenever something changes. This is called server-sent events, and browsers have it built in as `EventSource`.

Ann checks off the milk, and Bob is in another aisle:

1. Ann's page sends her change with `sync`, as always.
2. **`server.go`, `sync`** saves it and calls `s.bell.ring()`.
3. **`live.go`:** each open page has its own goroutine running `live`, which sleeps in a `select`. `ring` wakes them all up, and each one sends its page the number of the newest change, such as `data: 412`.
4. **`app.js`, `hearSignal`:** Bob's page has only got as far as 411, so it calls `sync()` and gets the milk. Ann's page has 412 already and does nothing.

The signal says only that something changed, and not what. `sync` already knows who may see what, so the signal needs no rules of its own. It also makes a lost signal harmless, because the next one leads to everything that was missed.

**The bell is like an interrupt flag.** In C on a small controller, the interrupt sets `changed = true` and the main loop does the work. Setting the flag twice before the loop gets to it is no problem. Here the flag is a channel with room for one message. `ring` puts a message in, and if there is one already, the `default` in its `select` skips it. The difference is that a goroutine can sleep until the flag is set, where a loop has to keep looking.

**When the connection breaks.** `EventSource` connects again by itself after a second, and the first line it gets is the newest number, so the page catches up. But a phone that loses its signal may not notice that the connection is dead. So the server sends the number every 5 seconds even if nothing changed, like the heartbeat between a robot and its driver station. `checkStream` in `app.js` starts a new connection after 12 seconds of silence. It also closes the connection while the page is hidden, to save the phone's battery.

**The old way is still there.** The page also syncs every 30 seconds, in case something on the way blocks the signals.

## Room to grow

To give items a new detail, add a field to `item` in `items.go`, a column with a new step in `upgrades.go`, and a word in `itemColumns`, `scanItem` and `writeItem`. In `app.js`, add it to `blankItem`. `color` and `icon` are the newest example. Browsers may still have items saved without the new field, so `loadState` fills it in: `item.color ??= ''` means "if it is missing, set it to this". Saving, syncing and the history then work by themselves, because they handle fields by name.

For something small there is also `extra`, a JSON object that the server stores without looking inside. Its Go type is `json.RawMessage`, which tells the JSON library to hand over that part as plain text. That needs no change on the server at all, up to 10,000 bytes for each item (`maxExtra`). The price is that the compiler and the database can't check what is in there, or search it.

## Three ideas used in both

- **Change numbers.** The server gives every saved change the next number. A browser says "the newest I have is 41" and gets only what came after.
- **Deleting is a mark.** The server keeps the row and sets `deleted`. Without it, your other devices would never learn that the item had gone. Deleting a list marks only the list, and what is inside goes out of sight with it. So Undo only has to take the mark off again.
- **Never trust the browser.** Anyone can send the server any message without using the page. So the server checks everything itself, even what the page already checked.

## Try it

You need Linux or a Mac. On Windows, use WSL, because the program relies on two Linux features that Windows lacks. Install [Go](https://go.dev/dl/) 1.27 or newer (step 1 of [INSTALL.md](INSTALL.md) has the commands for Linux), open a terminal in this folder, and run:

```
go build -o todo .
./todo serve
```

Open `http://localhost:8080/`. The files in `web` are copied into the program when it is built. After any change, press Ctrl+C, build and start again, and reload the page.

Three small changes to start with:

1. **JavaScript:** in `app.js`, change `UNDO_MS` so the Undo bar stays for 15 seconds.
2. **JavaScript:** in `buildTree`, swap `a.position` and `b.position` to turn the order of everything around.
3. **Go:** in `password.go`, change `minPassword` to 12. Then find the two places in `app.js` that tell people it's 10. The compiler can't catch that kind of mismatch.

`go test .` runs the automatic checks in the files that end in `_test.go`. Run it after changing any Go code.

In the browser, press F12 and open the Console. JavaScript errors appear there, and `console.log(state)` in the code is the equivalent of `printf`.
