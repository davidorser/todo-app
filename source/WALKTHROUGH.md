# How the to-do app works

This is a tour of the code for someone who knows C or C++ but is new to Go and JavaScript. Read it with the files open. Names in `code font` are things you can search for.

## The big picture

There are two programs:

- **The server** is written in Go and runs on your Linux machine. It hands out the web page, checks passwords and keeps the database.
- **The page** is written in JavaScript and runs inside each visitor's browser. It draws the lists and reacts to clicks.

They share no memory. They talk only by sending text messages called requests and replies, in a format called JSON.

If you think in FRC terms, the page is like the driver station and the server is like the robot. Neither one has a `loop()` that you write, though. Setup code says "when this happens, call that function", and then the program waits. The loop exists, but the browser and Go's web library run it for you.

| File | What it does |
|---|---|
| `main.go` | Starts and stops the server, and handles the command line |
| `server.go` | One function for each kind of request |
| `store.go` | Everything that touches the database |
| `people.go` | Reads `users.txt` |
| `password.go` | Scrambles and checks passwords |
| `web/index.html`, `web/style.css` | The page's parts, and how they look |
| `web/app.js` | Everything the page does |
| `web/sw.js` | Lets the page open offline. The hardest file here, so leave it for last |

## Follow one click

You type "Milk" and press Add. This is what runs:

1. **`app.js`, near the end:** the `submit` listener on `add-form` runs. It makes an object with `newItem(text)`, adds it to `state.items` and calls `dataChanged()`.
2. **`dataChanged()`** saves a copy in the browser, redraws the page, and asks for a sync 0.3 seconds later.
3. **`sync()`** collects every list and item marked `dirty` and sends them with `ask('sync', ...)`.
4. **`server.go`, `sync`:** Go's web library calls this function because `newHandler` connected it to `/api/sync`. It checks who you are and that the changes are valid.
5. **`store.go`, `sync`:** saves the changes in SQLite and finds everything the browser hasn't seen yet.
6. **Back in `app.js`,** `mergeReply()` clears the `dirty` marks and adds what came from your other devices. Then `render()` redraws.

Other devices ask for changes every 30 seconds while the page is showing, and also when you return to it.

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
| `list` | `store.go` | One named list, and its rule for checked items |
| `item` | `store.go` | One to-do. Its `List` field says which list it is on |
| `foundList` | `store.go` | One search result, for "Find a list" |
| `news` | `store.go` | What `sync` returns: the lists and items a browser hasn't seen |
| `user` | `store.go` | One account in the database |
| `person` | `people.go` | One line of `users.txt` |
| `people` | `people.go` | All of `users.txt` |
| `signInRequest`, `syncReply` and similar | `server.go` | The shape of one message |

### Pointers without the danger

`*` and `&` mean what they do in C, with three changes. You use `.` even through a pointer, never `->`. There is no pointer arithmetic. You never call `free`, because Go finds unused memory and reclaims it, so returning `&server{...}` from a function is safe.

### Capital letters

A name that starts with a capital letter can be used by other packages. A lower-case name is private to this program. That is why `item` has fields such as `Text`: the JSON library is another package and has to see them. The text in backquotes gives the name to use in JSON:

```go
Text string `json:"text"`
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

### Many requests at once

Go's web library runs each request in its own goroutine, which is like a very cheap thread. Two requests can therefore run the same function at the same moment. That is why `failures` and `people` have a `sync.Mutex`: only one goroutine can hold the lock, so the others wait their turn. SQLite looks after its own data.

`main.go` also uses channels, in `serve`. A channel passes a value from one goroutine to another. `select` waits until one of several channels has something.

## JavaScript, using this code

### Variables have no types

`const` makes a name you can't point at something else. `let` makes one you can. Neither says a type, and nothing checks for you: a misspelled field name gives you the value `undefined`, not an error. This will be the biggest change from C++.

### Objects are bags of named values

You don't declare a struct first. You write one:

```js
return { user: '', rev: 0, items: [] };
```

This app uses objects only as plain structs, and defines no classes. There are three shapes to know. `state` is everything the page remembers, described at its declaration. A list is what `newList` returns and an item is what `newItem` returns, with the same fields as Go's `list` and `item` plus `dirty`.

An object can hold another object. Every item has `extra: {}`, an empty bag for later. See "Room to grow" below.

A variable holds a reference to an object, like a pointer. After `const item = findItem(id)`, changing `item.done` changes the item in the list. That is why `copyOf` exists: `const b = a` would give two names for one object, but `{ ...a }` makes a new object with the same fields. C++ is the other way around, because `Item b = a;` already copies a struct.

### `===`

Always use `===` and `!==`. The two-character `==` converts types first, so `0 == ''` is true.

An empty string, `0`, `null` and `undefined` all count as false. The code relies on this: `if (item.dirty)` means "if the mark isn't empty".

### Functions are values

Like a function pointer in C, a function can be passed to another function. The arrow form writes a small one in place:

```js
state.items.find((item) => item.id === id)
```

Read it as "find the item for which `item.id === id`". Unlike a C function pointer, it can use variables from around it, such as `id` here. This is how each row's delete button in `makeRow` remembers which item it belongs to.

### `filter`, `map` and `find` instead of loops

These are built into every array and take a function, a bit like the ones in C++'s `<algorithm>`. `doneIds` uses two in a row:

```js
return state.items
  .filter((item) => item.list === state.current && item.done && !item.deleted)
  .map((item) => item.id);
```

`filter` returns a new array with only the elements for which the function is true. `map` returns a new array with the function's result for each element. Neither changes the original.

### One function for two kinds of object

`mergeInto` works on lists and on items. In C++ that would need a template or a shared base class. JavaScript only looks up a field by name when the line runs, so any object with an `id` and a `dirty` will do.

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

`choosingList` is an ordinary true or false variable. `chooseList` sets it when you press "All lists", and `showList` clears it when you pick one. On a wide screen the class makes no difference, because no rule there mentions it.

When two CSS rules disagree and are equally specific, the later one in the file wins. That is why the rule that hides `all-lists` on wide screens comes after the one that shows it.

## How the lists are stored

The database has three tables for this, all in `store.go`:

- **`lists`** has one row for each list, with its name and its rule for checked items.
- **`items`** has one row for each to-do. `list_id` says which list it is on, like a pointer stored as a value.
- **`members`** has one row for each pair of a person and a list. So each list has its own set of people, and sharing a list means adding a row.

A `JOIN` puts two tables side by side. This one, from `firstList`, matches each list with its rows in `members`, then keeps those of one person:

```sql
SELECT id FROM lists JOIN members ON list_id = id WHERE user_id = ? AND role = 'owner' AND NOT deleted
```

The `?` is filled in by the database library. Never paste text into SQL yourself, because text from a visitor could then change the command.

**Changing the layout.** The database remembers its version number. `upgrades` is a slice with one step for each version, and `migrate` runs the ones this database hasn't had, after saving a copy next to it. `upgrades[version:]` means "from number `version` to the end". It is all one transaction (`tx`), which means either every step happens or none does.

**Checking something off** is decided in `toggleItem` in `app.js`. If the list has `removeDone`, the item is deleted. Otherwise it is marked `done` and moves below. The server only stores the rule.

## How sharing works

Each row in `members` has a `role`:

| Role | Who | What they can do |
|---|---|---|
| `owner` | Made the list | Everything, including sharing, renaming and deleting |
| `invited` | It was shared with them | Find it. It isn't on their page yet |
| `member` | They found it and pressed Add | Add, change, check off and delete items, or leave |

Follow it in `store.go`. `share` adds an `invited` row, `find` searches, `add` turns `invited` into `member`, and `unshare` deletes the row. Each one starts with `roleOn`, which asks what this person may do.

**Names and codes.** A list has three things that identify it:

- **`name`** is for people. Two lists may have the same one.
- **`code`** is also for people, but always unique. `newCode` picks letters and digits at random and checks that no list has them. The `UNIQUE INDEX` in the database is a second guard: SQLite itself refuses to store the same code twice. A list gets its code when it is first shared.
- **`id`** is for the program. You never see it on the page.

A code is not a password. `find` starts from the searcher's own rows in `members`, so it can't return a list that isn't shared with them, whatever they type.

**Taking someone off a list.** Their browser has a copy of the list, and nothing new arrives for a list you're no longer on. So every reply to `sync` also has `mine`, the ids of all your lists. In `app.js`, `mergeReply` forgets any list that isn't named there, and its items with it.

**Two people changing the same item.** The last change to reach the server wins, for the whole item. Changes to different items never clash.

## Room to grow

An item has a few fields that every to-do needs, such as `text` and `done`. Anything else goes into `extra`, which is a JSON object. In C you would add a field to the struct and rebuild everything that uses it. Here a new detail is just a new name in the bag:

```js
item.extra.note = 'Use the smoked paprika.\nServes six.';
item.extra.list = 'lq3x-8fk2';   // this item stands for another list
```

Neither exists yet, but they show how two plans fit in:

- **Longer notes:** `extra.note` needs only a bigger box on the page. The server already accepts up to 10,000 bytes of extras for each item (`maxExtra`).
- **Lists inside lists:** an item with `extra.list` holds the id of another list, the way a tree node in C holds a pointer to another node. The page would draw that list below the item. The server also needs new rules then, such as whether sharing the outer list shares the inner one, and a check against two lists that contain each other.

In Go, `Extra` has the type `json.RawMessage`. It tells the JSON library to hand over that part as plain text without looking inside. So the server saves and returns details it knows nothing about, and an older page that is still open doesn't lose them either.

The price is that the compiler and the database can't check what is in there. When something has to be searched or sorted on the server, such as a due date, give it a column of its own with a new upgrade step.

## Three ideas used in both

- **Revisions.** The server gives every saved change the next number. A browser says "the newest I have is 41" and gets only what came after.
- **Deleting leaves a marker.** The server clears the text but keeps a row marked `deleted`. Without it, your other devices would never learn that the item had gone. A deleted list keeps a marker too, and its items are removed with it. Deleting a list is final on the server, so Undo makes a new list with the same contents.
- **Never trust the browser.** Anyone can send the server any message without using the page. So the server checks everything itself, even what the page already checked.

## Try it

You need Linux or a Mac. On Windows, use WSL, because the program relies on two Linux features that Windows lacks. Install [Go](https://go.dev/dl/) 1.27 or newer, open a terminal in this folder, and run:

```
go build -o todo .
./todo serve
```

Open `http://localhost:8080/`. The files in `web` are copied into the program when it is built. After any change, press Ctrl+C, build and start again, and reload the page.

Three small changes to start with:

1. **JavaScript:** in `app.js`, change `UNDO_MS` so the Undo bar stays for 15 seconds.
2. **JavaScript:** in `render`, swap `a` and `b` in the sort line to put the oldest item first.
3. **Go:** in `password.go`, change `minPassword` to 12. Then find the two places in `app.js` that tell people it's 10. The compiler can't catch that kind of mismatch.

`go test .` runs the automatic checks in `server_test.go`. Run it after changing any Go code.

In the browser, press F12 and open the Console. JavaScript errors appear there, and `console.log(state)` in the code is the equivalent of `printf`.
