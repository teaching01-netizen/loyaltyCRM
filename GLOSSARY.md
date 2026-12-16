# Check-in

Warwick attendance and rewards: staff check students into classes with a rotating QR code, award class points, and fulfil reward redemptions. This system owns the data.

## Language

### People and teaching

**Student**:
A learner identified for humans by W-code, holding points, check-ins, and redemptions.
_Avoid_: user (for a student), account

**Session** (class):
One meeting of a course, carrying both its course and its attendance campaign. A class session is never a sign-in.
_Avoid_: class session and sign-in session used interchangeably

**Campaign**:
A points rule — kind and amount and per-student limit — that appears only as a property of a class, never as a screen of its own. For a class award the per-student limit counts awards within that one Session; for a campaign award it counts across every Session carrying the Campaign.
_Avoid_: promotion, offer

### Points

**Ledger entry**:
One signed, append-only row moving a student's points, of an origin: class, campaign, adjustment, redemption. A scan that earns points is a `class` entry with no staff actor; a spend, a student cancellation and a staff rejection are `redemption` entries, and a reversal is linked to the entry it reverses.
_Avoid_: transaction, balance edit

**Correction**:
A new ledger entry that reverses an earlier entry, linked to it. History is never rewritten. A Correction reverses Balance but does not reopen Eligibility: the corrected award still counts toward both caps. A Correction always reverses the whole entry, at most once, and cannot itself be corrected.
_Avoid_: undo-as-delete, edit

**Balance**:
The materialised points a student currently holds, always agreeable with the sum of their ledger entries.
_Avoid_: ledger sum computed on read

### Student pocket

**Student pocket**:
The student's own surface as one place: home, catalogue, bag, and spending points — reached the same way however identity was proven.
_Avoid_: student portal, member area

**Capability**:
Proof of who the student is, of kind scan or login. A scan capability is short-lived and fixed; a login capability slides with use.
_Avoid_: token (for either kind without naming the kind), student session

**Catalogue**:
The rewards a student can see, each with the points still needed from what they hold.
_Avoid_: rewards list, shop

**Bag**:
The redemptions a student holds — awaiting, delivered, rejected, or cancelled — and where each is collected.
_Avoid_: orders, purchases

**Eligibility**:
Whether a student may check in to, or be awarded for, a class — one rule, the same on every surface that shows it.
_Avoid_: can_award and can_check_in as unrelated flags