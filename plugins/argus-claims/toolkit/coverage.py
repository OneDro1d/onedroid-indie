# SPDX-License-Identifier: Apache-2.0
"""What a split of a claim into facts may not drop: the ONE list, read by both checkers.

    split.py   `split accept`: the splitter agent's children of a listed claim (verbatim spans of it)
    askback.py `revise accept`: the reviser's facts of a claim the witness could not tell (its own sentences)

A claim says several things at once; a split into one fact per claim is only honest when no word that limits, strengthens,
negates or compares the claim is lost on the way. So every item of the parent that the CLASSES below find must appear in at
least one child. The check is on words, not on meaning: it refuses a split that drops one, and says which word.

    dropped(parent, children) -> the first word of the parent that no child holds, or None

The first dropped word is the one that comes first in the parent (a longer item first when two start at the same place:
"more than" before "more"). Stdlib only.
"""
import re

MAX_CHILDREN = 8  # a split has 2 to 8 children

NUMBER_WORDS = ("zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve",
                "thirteen", "fourteen", "fifteen", "sixteen", "seventeen", "eighteen", "nineteen", "twenty", "thirty",
                "forty", "fifty", "sixty", "seventy", "eighty", "ninety", "hundred", "thousand", "million", "billion",
                "dozen")
MONTHS = ("January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November",
          "December", "Jan", "Feb", "Mar", "Apr", "Jun", "Jul", "Aug", "Sep", "Sept", "Oct", "Nov", "Dec")
QUALIFIERS = ("up to", "at least", "over", "more than", "less than", "under", "only", "every", "all", "first", "since",
              "on average", "about", "around", "approximately", "fully", "never", "always", "per")
NEGATION = ("not", "no", "none", "nor", "without", "cannot", "neither")
NEGATION_SUFFIX = "n't"
COMPARISON = ("than", "more", "less", "fewer", "most", "least", "higher", "lower")
SYMBOLS = ("%", "€", "$", "£", "×", "x")
UNITS = ("ms", "s", "GB", "MB", "credits", "tokens")
TIME_BOUNDS = ("before", "after", "until", "by", "within", "between")

CLASSES = ("numbers", "dates", "names", "qualifiers", "negation", "comparison", "symbols", "time bounds")

_WORD = r"(?<![A-Za-z0-9_'’])%s(?![A-Za-z0-9_'’])"
_FIGURE = re.compile(r"(?P<pre>[€$£])?(?P<num>(?<![A-Za-z0-9.,])[0-9]+(?:[.,][0-9]+)*)"
                     r"(?:(?P<post>%|(?:\s?[×x](?![A-Za-z0-9]))|(?:\s?(?:ms|s|GB|MB|credits|tokens)(?![A-Za-z0-9]))))?")
_NUMBER_WORD = re.compile(_WORD % ("(" + "|".join(NUMBER_WORDS) + ")"), re.I)
_MONTH = re.compile(_WORD % ("(" + "|".join(MONTHS) + ")"))
_CAP = re.compile(r"[A-Z][A-Za-z0-9’'-]*")
_SENTENCE_END = re.compile(r"[.!?:;]\s*$")
_NT = re.compile(r"[A-Za-z]+n[’']t(?![A-Za-z])", re.I)


def norm(text):
    """The text with every run of whitespace one space, as the splitter's children are compared to it."""
    return " ".join(str(text).split())


def _phrase(words):
    return re.compile(_WORD % ("(?:" + "|".join(re.escape(w).replace(r"\ ", r"\s+") for w in words) + ")"), re.I)


_RE = {"qualifiers": _phrase(QUALIFIERS), "negation": _phrase(NEGATION), "comparison": _phrase(COMPARISON),
       "time bounds": _phrase(TIME_BOUNDS)}


def _name_words(text):
    """(position, word) of each capitalised word that is a name: not the first word of a sentence, unless it is an
    acronym or has a capital inside it (OneDroid, SOC)."""
    out = []
    for m in _CAP.finditer(text):
        before = text[:m.start()].rstrip()
        first = before == "" or _SENTENCE_END.search(before) is not None
        word = m.group(0)
        if first and not (len(word) > 1 and (word.isupper() or any(c.isupper() for c in word[1:]))):
            continue
        if word in MONTHS:
            continue  # a month is a date, below
        out.append((m.start(), word))
    return out


def items(text):
    """[(position, class, word, how)] of what the text holds that a split may not drop. `how` is the regex a child must
    match (case-insensitively) to hold it."""
    text = norm(text)
    found = []
    for m in _FIGURE.finditer(text):
        num = m.group("num")
        found.append((m.start("num"), "numbers", num, re.compile(_WORD % re.escape(num) if num[-1].isalnum() else re.escape(num))))
        pre, post = m.group("pre"), (m.group("post") or "")
        if pre or post:
            symbol = pre or post.strip()
            whole = re.compile((re.escape(pre) if pre else "") + re.escape(num) + (r"\s?" + re.escape(post.strip()) if post else "")
                               + (r"(?![A-Za-z0-9])" if post and post.strip()[-1:].isalnum() else ""), re.I)
            found.append((m.start(), "symbols", symbol, whole))
        if re.fullmatch(r"(19|20)[0-9]{2}", num):
            found.append((m.start("num"), "dates", num, re.compile(_WORD % num)))
    for m in _NUMBER_WORD.finditer(text):
        found.append((m.start(), "numbers", m.group(0).lower(), _phrase([m.group(0)])))
    for m in _MONTH.finditer(text):
        found.append((m.start(), "dates", m.group(1), re.compile(_WORD % re.escape(m.group(1)))))
    for pos, word in _name_words(text):
        found.append((pos, "names", word, re.compile(_WORD % re.escape(word))))
    for cls, rx in _RE.items():
        for m in rx.finditer(text):
            word = norm(m.group(0)).lower()
            found.append((m.start(), cls, word, _phrase([word])))
    for m in _NT.finditer(text):
        found.append((m.start(), "negation", NEGATION_SUFFIX, re.compile(re.escape(m.group(0)), re.I)))
    order = {c: i for i, c in enumerate(CLASSES)}
    found.sort(key=lambda f: (f[0], -len(f[2]), order[f[1]]))
    return found


def required(text):
    """[(class, word)] of the parent, in the order dropped() reports them, each word once."""
    seen, out = set(), []
    for _pos, cls, word, _how in items(text):
        if (cls, word) not in seen:
            seen.add((cls, word))
            out.append((cls, word))
    return out


def dropped(parent, children):
    """The first (word) of `parent` that no child holds, else None. A child holds an item when its own text matches it."""
    kids = [norm(c) for c in children]
    seen = set()
    for _pos, cls, word, how in items(parent):
        if (cls, word) in seen:
            continue
        seen.add((cls, word))
        if not any(how.search(k) for k in kids):
            return word
    return None
