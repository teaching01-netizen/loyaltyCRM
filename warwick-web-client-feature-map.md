# Warwick HumanTix — Student Web Client (`/web`) Deep Dive

> Explored 2026-12-04 via the OpenCode browser against `https://warwick.humantix.cloud/web/home`. Read-only: no check-ins, redemptions, joins, or profile edits were performed. Public screens were explored before login; authenticated screens were then verified after the user logged in with LINE. Check-in and redemption internals remain inferred from the shipped JavaScript because no mutation was executed.

## 1. Architecture

- **App:** Angular SPA (ES2015/ES5 bundles, Angular 8-era code), version `1.0.1`, served from `/web/` on the Warwick host.
- **API base:** `https://warwick-api.humantix.cloud` — a separate service from the admin site `/admin/api/...`.
- **Envelope:** API responses use `{ Code, Count, Message, MessageAlt?, Results }`; `Code = 200` is success, `403` is `Authorization has been denied for this request.` with a Thai `MessageAlt`.
- **Auth:** LINE Login OAuth 2.1 (`https://access.line.me/oauth2/v2.1/`), redirect URI `https://warwick.humantix.cloud/web/authorization`, scope `profile openid`, `bot_prompt=aggressive`. Token is stored client-side in `localStorage` as `c_n_o_war_wick_line_token` (`{token_type, access_token}`) plus `c_n_o_war_wick_line_profile` and `c_n_o_war_wick_profile`; `Authorization` header is `<token_type> <access_token>`, or `-` when absent.
- **Client config:** `apiURL`, `version`, LINE `url`, `redirect_uri`, `client_id` (`1655637751`) and a `client_secret` literal are compiled into the public `main-es2015.*.js` bundle.
- **Local storage encryption:** the storage service AES-encrypts all values with the hard-coded passphrase `warwick` under the key prefix `c_n_o_war_wick_`. This obscures tokens at rest but is trivially reversible from the public bundle.
- **Polling:** app root calls `myProfile()` every 60 seconds and on profile events; 403 on `/api/myProfile` clears profile/line_profile and sends the user home.
- **UI stack:** Bootstrap 5, jQuery, AOS scroll animations, SweetAlert2 confirm/toasts, custom CSS; mobile-first card layout.

## 2. Routes and screens

| Route | Screen | Auth | Behaviour |
|---|---|---|---|
| `home` | Landing | public | 3 featured rewards, 3 courses, See All links |
| `course` | Course list | public | Tabs All Courses / My Courses, search, paging (`page_size=15`), cards |
| `course/:id` | Alternate course route | public | Same list component |
| `course-detail/:id` | Course detail | mixed | Course info, class list, check-in modal when a QR token is pending |
| `rewards` | Reward catalogue | public | 10-per-page cards, reward modal, Redeem action only when logged in |
| `howto` | How to get Rewards | public | Single image URL from `/api/HowTo` |
| `my-profile` | Profile + point history | required | Redirects to home when no cached profile |
| `my-bag` | Redemptions | required | Three tabs: Redeemed / Recieved / Canceled (site spelling) |
| `join-warwick-rewards` | Account linking | public | W Code + student phone + parent phone form |
| `authorization` | LINE OAuth callback | public | Exchanges code, resolves QR token, routes onward |

Observed without login: `my-profile` and `my-bag` redirect to `/web/home`; `course-detail/2310` renders course name, cycle, teacher, detail but no class cards. After login the same route renders all 10 class cards, so the class list is authenticated-path only (`getmycoursebyId`).

## 3. API catalogue (observed from the bundle and live calls)

Public / readable without LINE token (requests still need an `Authorization` header; `-` works):

- `GET /api/course/getallcourse?page=1&page_size=N&keyword=` — 36 published courses; `Count` equals returned results.
- `GET /api/course/getcoursebyId?course_id=2310` — course detail with `classes[]`.
- `GET /api/course/getallreward?page=1&page_size=N&keyword=` — 40 published rewards.
- `GET /api/course/getrewardbyid?reward_id=44` — reward detail.
- `GET /api/HowTo` — returns one content image URL.
- `GET /api/ParticipantToken?token=<guid>` — resolves a QR token to course/check-in data.

Requires LINE token (returns 403 unauthenticated):

- `GET /api/myProfile` — student profile; 403 clears cached profile.
- `GET /api/course/getmycourse?page=&page_size=&keyword=` — enrolled courses.
- `GET /api/course/getmycoursebyId?course_id=` — enrolled course detail with class cards and `is_finished`.
- `GET /api/course/getmyrewardbyid?reward_id=` — reward detail with `insufficient_point`, `redeemed`, points.
- `GET /api/MyBag` — `{ Redeemed, Recieved, Canceled }`.
- `GET /api/point` — `{ point, msg }` for the post-check-in points modal.
- `GET /api/transaction?page=&page_size=&year=&month=` — point history.

Mutations (not exercised): `POST /api/Join`, `POST /api/Redeem` body `{reward_id}`, `DELETE /api/Redeem` body `{redeem_id}`, `POST /api/ParticipantToken` body `{course_id, campaign_id}`.

## 4. Observed data shapes

`CourseSummary`: `{ course_id: 2310, course_name, course_cycle, image_url, classes: 10 }`.

`CourseDetail`: `{ course_id, course_name, image_url, cycle, teacher, detail, classes: [{ course_id, course_name, campaign_id: 67, campaign_name: "Class Attendance 1", is_finished: false }] }`. Note the same campaign IDs as the admin side (67 = Class Attendance 1).

`RewardSummary`: `{ reward_id: 44, reward_name, point: 4000, image_url, redeem_id: null, desc: null, redeem_date: null, insufficient_point: null, redeemed: null }`. The last four fields are meaningful only on the authenticated detail call.

`Transaction` row: `{ trans_type: "Got Points" | "Lost Points", campaign_name, couse_name (typo), point, trans_date }`; rendered as `dd/MM/yyyy HH:mm` with a month selector for the current year and previous 5 months.

`MyBag` tabs expose `reward_name`, `point`, `redeem_date`, `redeem_id`; client-side search filters on `reward_name` only.

`ParticipantToken` result contains at least `course_id` and `campaign_id`; the POST result is `{ m_Item1: bool, m_Item2: string }` where the boolean means check-in accepted and the string is the toast message.

## 5. End-to-end check-in flow (the central client operation)

1. A teacher opens the QR in the admin check-in page; Warwick returns a QR image encoding a URL with a `token` GUID.
2. A student scans it in LINE. The LINE in-app browser rewrites the URL to `?liff.state=%3Ftoken%3D...`; Android parses `liff.state` by stripping `?token=`, iOS parses the raw URL between `token=` and `#access_token`.
3. App root stores the value as `class_attendance_token` in `localStorage`.
4. `GET /api/ParticipantToken?token=<guid>` resolves it to `{course_id, campaign_id, ...}`; if the token is invalid the API returns HTTP 500 with a full .NET stack trace (`ValidateToken` -> `Guid should contain 32 digits...`).
5. If no cached profile exists, the app starts LINE OAuth with `state = token`, exchanges the `code` for a LINE token using the embedded client secret, fetches the LINE profile, then calls `/api/myProfile`:
   - profile exists: store `class_attendance`, clear the token, navigate to `course-detail/{course_id}`.
   - profile missing: navigate to `join-warwick-rewards`; after submitting W Code + phones, the profile is created and the token is reused.
6. On `course-detail/:id`, a pending `class_attendance` plus a cached profile opens a non-dismissible Bootstrap modal showing the course name and a Check in button.
7. Pressing Check in calls `POST /api/ParticipantToken` with `{course_id, campaign_id}`; the result tuple drives success/error toasts. Storage keys are cleared, the modal closes, and after a 2-second delay the points modal (`GET /api/point`) and enrolled-course refresh run.
8. The authorization callback route also handles `error=access_denied` ("Please allow access to line profile") and routes home.

## 6. Reward and profile operations

- Reward cards open a modal. Logged-out users see points/reward info but no Redeem action; logged-in users get `getmyrewardbyid` data with `insufficient_point` and `redeemed` flags.
- Redeem requires a SweetAlert confirmation, then `POST /api/Redeem {reward_id}`; success toast and modal close. Failures show `Message`.
- My Bag has three tabs; cancel calls `DELETE /api/Redeem {redeem_id}` after confirmation, then reloads the bag.
- Profile page shows avatar, current points, point-expiry date, a month filter over point history, image cropper upload (512x512), and a logout control that clears `line_token` and `line_profile` and navigates to `login`.
- Join form validation: W Code required, student phone exactly 10 digits, parent phone exactly 10 digits; payload `{student_id, phone_no, parent_phone_no, mid: profile.userId, image_url: profile.pictureUrl, image_base64?}`.

## 7. Authenticated verification (user logged in during exploration)

- Nav shows the student name, nickname, current points (`10`), and a Logout control on every page.
- `My Profile`: avatar from `warwick-content.humantix.cloud`, name, nickname, point balance, My Bag button, and a Points History list with a six-month select (Dec 2026 back to Jul 2026).
- Point history for this account contains exactly one row for Aug 2026: `Got Points | Joined Warwick Rewards | +10 | 02/08/2026 12:12` — the client view of admin campaign `C0001`.
- `My Courses` tab shows `0` for this account, but the published `course-detail/2310` page renders 10 class cards (Class Attendance 1 to 10), none marked Finished (`is_finished: false`).
- `My Bag` shows `Redeemed (0)`, `Received (0)`, `Cancelled (0)`.
- Reward modal (authenticated) shows my points (`10`), the reward name and point cost (e.g. 4,000), guidance text and a **Redeem** button; the client-side `insufficient_point` guard is only enforced after confirmation, so the button is visible even with insufficient points.
- No mutation was executed: Redeem, Cancel, Join, check-in, and profile-edit were not triggered.

## 8. Security and robustness observations

1. **LINE client_secret is shipped in the public JS bundle** and used directly from the browser for the authorization-code exchange — anyone can read it.
2. **Check-in token travels in URLs / `liff.state` and is stored in `localStorage`**, so it is readable by scripts on the origin and can leak through history/referrers; no HttpOnly cookie is used on this client.
3. **Invalid tokens produce HTTP 500 with a stack trace** exposing internal class/method names and source paths (`WarWick.Business.ApiBiz.ValidateToken`, `C:\Indigy\Code\WarWick\...`).
4. **Public catalogue APIs require an `Authorization` header but accept `-`**, so the header is a convention rather than a real gate; authenticated endpoints return a clean 403 envelope.
5. **Client-side route guard trusts an AES-encrypted cached profile** (`c_n_o_war_wick_profile`) whose key (`warwick`) is in the public bundle, so it is a UX guard, not a security boundary; the API still enforces 403.
6. **Visible product/publishing difference:** admin lists show 205 courses / 44 rewards; the web client shows only 36 published courses / 40 published rewards — publication state is a separate, server-side filter.
7. **Public course detail renders course info but no classes** despite the API returning them; after login the same route renders all class cards. Confirmed authenticated-only path.
8. **Bilingual errors** (English plus Thai `MessageAlt`) indicate a Thai-facing student audience; copy and dates are localised (`dd MMM yyyy`, `dd/MM/yyyy HH:mm`).

## 9. Connection to the admin side and the local project

- The client consumes the same objects as the admin console: `course_id` 2310, `campaign_id` 67 ("Class Attendance 1"), `reward_id` 44. Admin Attendance campaigns are the client classes.
- Admin `GetQRCode` produces the token that this client resolves; the local command center reproduces the teacher side of that flow (persistent QR rooms) while the student side remains Warwick-owned.
- The student app has no teacher functionality, no manual check-in, and no attendance reporting — it is catalogue, check-in, points, and rewards only.
