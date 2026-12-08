# 05 The Student Surface

The staff surface is designed. This one is not yet: it is the staff system at phone width, with three tabs and English strings. This document is the design work for it.

Read [00-taste-direction.md](00-taste-direction.md) first. The direction does not change. What changes is that this surface is a different room in the same house.

## 1. What I built, and why it is not designed

| What exists | Why it is not design |
|---|---|
| Three tabs: Check in, Rewards, My bag | A tab bar gives browsing the same weight as the one thing the student came for. They arrive by scanning, so browsing is a second errand, not a peer |
| Every string in English | The documented policy is Thai primary, English secondary on this surface. A Thai student reading "Need 30 more points" is reading a language they use at school all day in a second language |
| 15px body, 13px metadata | That is a coordinator's density at arm's length. A student in a corridor wants 17px and 20px, and Thai needs the room |
| A bordered card for the points moment | The product's one reward is drawn as a form. It should be the loudest thing on the screen |
| `Need 30 more points` | A fact with no next step. The system knows a class is worth 10 points, so it can say `2 more classes`, which a student can act on |
| `Waiting for pickup` | Anxiety. It does not say where or when |
| `Payton Rodboon` over a W-code | A student knows themselves by nickname. The code is the verifier, not the name |

## 2. The direction: The Pocket

One line: the same system, at a student's scale, in their language, with no chrome.

Not a second design system. The palette, the radius scale, the two hues, the sheet, the presence mark and the print-feedback rule all stay. What changes is scale, language, and how much furniture the page carries.

## 3. The four moves, each with its cost

1. **One job per visit, so no chrome.** No top bar, no tabs. The page is the job: check in, or the reward list, or the bag, reached from one quiet line under the main content (`รางวัล 3 · กระบ๋า 1 รอรับ`). **Cost:** browsing costs one extra tap. That is the right trade only because the arrival is the overwhelmingly common visit, and a tab bar is a permanent tax on it to serve the rarer one.
2. **Thai first, English beneath.** Every string Thai at body size, its English at `--text-sub` in `--muted`. **Corrected by the prototype:** duplicating every line in English did not read as a bilingual page, it read as one page saying everything twice, and only the last line had both languages, which looked arbitrary. The rule is now **one language per page, Thai, and the device's locale decides once a dictionary exists.** The Looped Thai face is still planned for the display lines only, loaded by this route's own CSS chunk so the staff bundle never pays for it. **Cost:** 60 to 80 KB of Thai on the student route if that face lands, and an exchange student reads Thai.
3. **Identity once, then remembered.** The number is asked on the first visit and remembered on that phone until the student signs out, renewed as it is used, with a visible `ไม่ใช่ฉัน` (not me) escape as a line, not a menu. **Cost:** a shared classroom phone remembers the wrong student. That is why the escape is always visible and why ending a session is one tap from the bag.
4. **The distance, not the number.** A reward the student cannot afford says how many classes away it is, computed from the attendance campaign's points and this class's value. `อีก 2 คลาส` is something a student can do; `อีก 30 คะแนน` is a wall. Above five classes the copy falls back to points, because `อีก 27 คลาส` is also a wall. **Cost:** only true when the campaign pays per class. When it does not, the copy is points and the design must say so rather than invent a class value.

## 4. The three moments

The page is not a set of screens. It has three moments, and everything else is a list.

### 4.1 In

The scan lands. This is the product.

```
เช็คอินแล้ว                      13px, --muted
+10                             56px, mono, --ink
คลาสที่ 3 · วิทยาศาสตร์ ACT       15px, --body
130 คะแนน                       20px, mono, --ink
──────────────────────────────
รางวัล 3 · กระเป๋า 1 รอรับ         15px, --muted
```

- The check mark is 48px, an ink circle with a white tick, 240ms, and it is the only motion on the page.
- The number carries the moment. No card, no border, no confetti, no sound. The absence of ceremony is what makes it feel like a fact rather than a game.
- Everything else on the screen is quiet, so the number is the only thing that can be loud.
- Second scan of the same class: `คุณเข้าเรียนแล้ว` in `--muted`, no number bumped, no second tick. Silence is the correct confirmation of a duplicate.

### 4.2 Close

The student comes back, not to check in but to spend. The page opens on what changed since last time.

```
สวัสดี Latte                      20px, Looped Thai
130 คะแนน                        56px, mono
──────────────────────────────
ใกล้ถึงแล้ว                       13px, --muted
บัตรกำนัลเครื่องเขียน 150 บาท        17px
อีก 2 คลาส                       15px, --blue
```

`ใกล้ถึงแล้ว` (you are close) appears only when a reward is five classes or fewer away. This is the one piece of state the page computes rather than reads.

### 4.3 Pick up

The bag says where.

```
รอรับที่ออฟฟิศ                     15px, --ink
เปิด 9:00 ถึง 17:00              13px, --muted
บัตรกำนัล KAMU 100 บาท            17px
แลกเมื่อ 3 วันที่แล้ว               13px, --muted
```

The hours are a config value the school fills in. Without them the line is `สอบถามที่ออฟฟิศ` (ask at the office), which is honest rather than blank.

## 5. What each view becomes

| Now | Becomes |
|---|---|
| Identify form, English, 15px | `เลขนักเรียน` at 17px, one field, an input that opens the numeric keyboard |
| Three tabs | No tabs. The page is the job, and one quiet line reaches the other two |
| Rewards: name, description, points, button | Name in Looped Thai at 20px, points at 17px mono, distance in classes, and the button only when affordable |
| `Need 10 more points` | `อีก 2 คลาส` under five classes, `อีก N คะแนน` above, and `แลกได้เลย` when affordable |
| My bag: `Waiting for pickup` | `รอรับที่ออฟฟิศ`, with hours, and the date in words (`3 วันที่แล้ว`) |
| `Cancel` on an awaiting row | `ยกเลิก` as a quiet red text line, with a confirm that names the reward |

## 6. What the API needs

| Field | Where | Why |
|---|---|---|
| `per_class_points` | `GET /checkin/{token}/rewards` | The distance in classes. From the attendance campaign's points |
| `collection_hours` | the same response, or the session payload | `open 9:00 to 17:00`, filled by the school |
| `collection_point` | the same | `ที่ออฟฟิศ`, because "pick up" without a place is anxiety |
| `remember_days` | the identify response | How long this phone remembers the student, so the page can say it |

All four are small. The first is the only one that changes a sentence into a plan.

## 7. What I refuse on this surface

- **No confetti, no sound, no streak, no leaderboard.** A leaderboard in a school is a cruelty with data attached, and the students at the bottom are fourteen.
- **No mascot and no illustration.** The reward has a photograph; that is the one image the surface needs.
- **No gamified progress rings.** A ring around a number says nothing a number does not.
- **No second palette.** One new surface tint would be a second system. Scale, language and furniture carry the difference instead.
- **No push notifications.** LINE owns that channel, and a school asking for it has to ask LINE, not us.

## 8. What this costs

| Cost | Size |
|---|---|
| Thai Looped face, student route only | 60 to 80 KB, gzipped maybe 60 |
| Bilingual strings, every string twice | One pass with a Thai speaker, and a typed dictionary |
| The distance rule and its fallback | One API field and one branch |
| The remembered device | One cookie lifetime change and one escape |
| No tabs | One extra tap to browse |

The bundle is 150 KB gzipped today, against a 180 KB budget. The Looped face breaks that budget unless it is scoped to the student route, which Vite does per route chunk. That is the decision this document makes: scope it, do not raise the budget.

## 9. What the prototype settled, and what it left

The arrival was prototyped in three directions (Quiet, Slip, Message) and **Quiet was promoted**: the number carries the moment, no card, no border, no confetti, Thai only. It is in `/checkin/:token` now, with the reward distance computed from the campaign's points.

The prototype also settled the language rule above, and left one gap, which is now closed by a field rather than a screen.

**What was missing:** nothing answered "is *this* student in *this* class". The scan response said it once and the page held it in React state, so a reload asked for the number again, then offered the check-in button again even though the roster already had the student. A duplicate scan rendered a thin card for the same reason: the state existed only in the response.

**The field:** `GET /checkin/{token}/me` now carries `you`:

```json
"you": {
  "session_id": 1, "session_name": "Class Attendance 1",
  "checked_in": true, "checked_in_at": "…", "source": "qr",
  "points_earned": 10, "can_check_in": false
}
```

The page reads that on load, so the arrival is restored from the server, the check-in button is not offered for a check-in that happened, and the number is `points_earned` rather than nothing. One state, one source, and the arrival survives a reload. Verified in the browser: identify, arrival, reload, same arrival, header and body balances agree.

## 10. One decision for you

**Can the school give collection hours and a place?** `เปิด 9:00 ถึง 17:00`, `ที่ออฟฟิศ`. Without them the bag can only say `สอบถามที่ออฟฟิศ`, which is honest and weaker. Everything else in this document needs no decision.


## 11. The whole app: one loud thing per state

The arrival is designed. The other three states are still the staff list with Thai labels, which is not the same thing.

The whole-app position, in one line: **one column, one loud thing per state, and lists made of objects.**

### 11.1 One loud thing per state, and never two

| State | The loud thing | Everything else |
|---|---|---|
| Arrival | The number, 72px | One class line, one balance, one reward line |
| Rewards | The reward you are closest to: its image, its points, `อีก 2 คลาส` | The rest as rows with a 64px image |
| Bag | The voucher you are holding: its name, where, when | What you already received, muted |
| Identify | The class name, because a scan of the wrong class must be obvious | One field, one button |

This is the same rule as the roster: the exception is loud and the normal is quiet. The reward you are two classes from is the exception; the catalogue is the normal.

### 11.2 Lists are made of objects, not of rows

A reward without an image is a line of text, and a student choosing with their eyes has nothing to choose with. Every reward row carries an image at 64px, and the near reward carries it at full width. `image_url` exists in the schema and is empty in practice, which is the school's job, not the page's; the page must still have the slot.

The bag is the same: a voucher is an object you hold, so it is a block with a name, a place and a date, and `ยกเลิก` sits inside it as a quiet red line rather than a button on every row. A destructive control repeated down a list is a control that gets pressed by accident.

### 11.3 Four sizes, not seven

72 (the moment's number), 20 (a name), 17 (body), 15 (quiet). No 13px on this surface: a corridor is not a desk, and Thai at 13px in a corridor is a squint.

The staff system keeps its own scale. The student surface removes two steps from it rather than inventing a new one.

### 11.4 Data keeps its language; the page has its own

`ACT Science PPP (Oct - Dec 2026)` and `Class Attendance 1` are English because the school wrote them in English. `บัตรกำนัลเครื่องเขียน 150 บาท` is Thai because the school wrote it in Thai. The page around them is Thai.

This is why the page is not doubled: the copy is Thai, and the data is whatever the school typed. Two languages in one screenshot is correct here, and the rule that decides it is ownership: our copy is Thai, their data is theirs.

### 11.5 What is still chrome, and the next prototype

The three tabs are still a tab bar, and this document argues against it: it gives browsing the same weight as the arrival. The replacement is one line at the bottom, `รางวัล 3 · กระเป๋า 1 รอรับ`, with the page sliding between states.

That is an interaction model, and the last prototype showed that an interaction model needs prototyping rather than guessing. So it is **not built**: the tabs stay until the line is prototyped and chosen, and this section records the debt rather than pretending otherwise.


## 12. Audit: what a student sees when they open the site

Evidence from a fresh, signed-out session in a phone viewport, at `/`.

| What happens | What it means |
|---|---|
| `/` resolves to `/login?next=/courses` | The only door on this domain is the staff door |
| The screen is `Check-in`, then `Sign in with your staff account.`, then Email and Password | It says *staff* to the one person this product exists for |
| English, on a surface whose policy is Thai | The student page is Thai and the student door is English |
| **Zero links** on the page: no QR, no student number, no "I am a student" | A first-time student has no route in at all |
| `/checkin` and `/student` render "That page does not exist", with one button back to `/courses`, which bounces to this login | Two dead ends that teach nothing |
| A wrong password returns 401, and the client redirected on it, wiping the fields and the error and nesting `next` once per attempt | Silent failure. **Fixed**: the login route's own 401 no longer redirects, so the sentence appears and the address stays sane |

This is the largest gap the student surface has, and it is a decision, not a drawing.

### 12.1 The decision

A QR link is the door the product was designed for, and it works. A bare domain has no door, because the only identity this system has for a student is a token that is issued *in a class*. So the honest options are:

1. **A student door on the bare domain**: `เลขนักเรียน` and one button, which finds the classes that student is in today and offers the live one. It needs one endpoint: the classes for a student number, today. It is the most useful thing this product could have, and it is a promise the roster can keep.
2. **A signpost, not a door**: the domain says `สแกนโค้ดที่ครูเปิดอยู่ในห้องเรียน` and offers the staff sign-in behind one quiet link. It costs nothing, it is honest, and a student who opened the site learns what to do instead of reading a staff form.
3. **Nothing**: the domain is the staff console, the QR is the only student door, and the school tells students not to type the address. This is what exists now, and it is a support cost rather than a design.

My recommendation is (1), because it is the only one that survives a student who lost the QR, and (2) as what ships this week if (1) is not scheduled.

**What shipped is (2).** `/` is now a student door, Thai only: `เข้าเรียนในคลาสวันนี้`, `สแกนโค้ดที่ครูเปิดอยู่ในห้องเรียน`, three steps, and `ไม่มีโค้ด? ขอจากครูผู้สอนได้เลย`. The staff door is the last line of the page, `ครูและเจ้าหน้าที่ · เข้าสู่ระบบ`, and `/login` says `เข้าสู่ระบบ` and `สำหรับครูและเจ้าหน้าที่`, not "your staff account". A signed-in coordinator still lands on courses, and `/courses` is unchanged.

Verified in the browser: the bare domain stays at `/` with Thai copy, no instance of "staff" or "account" in the student-facing text, and the footer link opens the staff door.


## 13. The second door: number and phone

The QR is the door a student uses in a corridor. It is not the door for the student at home who wants their points, and until now there was none: the only identity was a code that a teacher had to be showing.

`/student/login` is that door, and it lives outside the staff shell: `เลขนักเรียน`, `เบอร์มือถือ`, `เข้าสู่ระบบ`. It is the same proof the school already holds, so there is no password to invent, reset or forget.

| Decision | Why |
|---|---|
| Either the student's phone or a parent's | The phone in a student's hand is often the one held for their parent |
| The same answer for a wrong number and a wrong phone | Two answers would let a stranger learn which number exists |
| Ten attempts, then one every six seconds | A number and a ten-digit phone are guessable given enough tries, and a login needs a speed limit |
| It is a second door, not a replacement | Scanning stays the visit a student makes in a corridor, and it must not require an account first |
| `/student` is their home, live classes first | The one loud thing is the class they can walk into now; the rest recede |
| One bottom bar: `คลาส · รางวัล · กระเป๋า` on every signed-in page | After a login the student arrives with no menu; spending must not depend on a class code that only exists during a lesson |
| Rewards and the bag read from `/student/rewards` and `/student/bag` | The catalogue belongs to the student. With no token the class value comes from their own courses, so `อีก 2 คลาส` still works |
| Check-in by login runs the same rules as a scan | One `Attendance` service is shared, so the two doors cannot grant different things |

Verified: a wrong phone and an unknown number both return 401 with one message, a short phone returns 422, and the correct pair returns the student. Then `/student` lists live classes with `เช็คอิน`, the check-in returns 201, a second one 200, the balance moves to 10, and the row reads `เช็คอินแล้ว`.

**Cost, stated honestly.** A number and a phone is a weaker proof than a password, and it always will be. It is right here only because the alternative was no door at all, and the rate limit is what keeps it from being a way in. If the school later wants something stronger, the phone is the step to replace, not the number.

**Two gaps that remain.** The class list has no dates, because session rows carry none, so `คลาสถัดไป` is ordered by sequence rather than by time. And a student who signs out lands on the student door, which is now right, but the landing does not offer the number field itself: it points at this page.
