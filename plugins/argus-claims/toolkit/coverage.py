# SPDX-License-Identifier: Apache-2.0
"""What a split of a claim into facts may not drop: the ONE list, read by both checkers.

    split.py   `split accept`: the splitter agent's children of a listed claim (verbatim spans of it)
    askback.py `revise accept`: the reviser's facts of a claim the witness could not tell (its own sentences)

A claim says several things at once; a split into one fact per claim is only honest when no word that limits, strengthens,
negates or compares the claim is lost on the way. So every item of the parent that the CLASSES below find must appear in at
least one child. The check is on words, not on meaning: it refuses a split that drops one, and says which word.

    dropped(parent, children, verbatim=False) -> the first word of the parent that no child holds, or None
    is_span(parent, child)                    -> a child that starts and ends on word boundaries of the parent
    at_start(parent, text), at_end(...)       -> a head that starts where the claim starts, a tail that ends where it ends
    opens_with_modifier(text)                 -> the MODIFIERS word a part opens with, or None
    dangling(children)                        -> the limiting word a child ends on, or None
    unheld_content(parent, children)          -> the first content word of the parent no child holds (by stem), or None
                                                 (the reviser's facts only; stem, content_words)

The first dropped word is the one that comes first in the parent (a longer item first when two start at the same place:
"more than" before "more"). Stdlib only.
"""
import re
from collections import Counter

MAX_CHILDREN = 8  # a split has 2 to 8 children

NUMBER_WORDS = ("zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve",
                "thirteen", "fourteen", "fifteen", "sixteen", "seventeen", "eighteen", "nineteen", "twenty", "thirty",
                "forty", "fifty", "sixty", "seventy", "eighty", "ninety", "hundred", "thousand", "million", "billion",
                "dozen")
MONTHS = ("January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November",
          "December", "Jan", "Feb", "Mar", "Apr", "Jun", "Jul", "Aug", "Sep", "Sept", "Oct", "Nov", "Dec")
QUALIFIERS = ("up to", "at least", "at most", "over", "more than", "less than", "under", "only", "every", "all", "first", "since",
              "on average", "about", "around", "approximately", "fully", "never", "always", "per")
NEGATION = ("not", "no", "none", "nor", "without", "cannot", "neither")
NEGATION_SUFFIX = "n't"
COMPARISON = ("than", "more", "less", "fewer", "most", "least", "higher", "lower")
SYMBOLS = ("%", "€", "$", "£", "×", "x")
UNITS = ("ms", "s", "GB", "MB", "credits", "tokens")
TIME_BOUNDS = ("before", "after", "until", "by", "within", "between")
FRACTIONS = ("half", "quarter", "third", "twice", "double", "triple", "percent", "per cent")
HEDGES = ("may", "might", "could", "can", "will", "would", "should", "expected", "planned")
# words a verbatim split (splitter) may drop: they join two facts and say nothing of their own
JOINERS = ("and", "but", "also", "while", "which", "that", "then")
# the joiners `split accept` takes off where it joins the head or the tail to a part ("and Polygon" after "... run on")
EDGE_JOINERS = ("and", "but")
# words that open a phrase limiting what comes before it, and that state nothing alone: "without an account", "since
# 2019", "before March", "per call", "than Redis". A part that opens with one is a modifier of the claim, not a statement:
# composed after the head it can make a claim nobody made ("Public records can be" + "without an account"). The splitter
# gives a modifier the parts share as the tail; `split accept` keeps a claim whole when a part that takes the head opens
# with one (split.check_split, "modifier part <word>").
MODIFIERS = ("without", "since", "per", "than") + ("before", "after", "until", "by", "within", "between")
# words no split may drop, verbatim or the reviser's, counted with multiplicity: "A or B" says less than "A" and "B" do
NEVER_DROPPED = ("or",)
# words after which a phrase is closed (_closed_in): the joiners only. A phrase followed by "or" is not closed: a child
# that ends there states one alternative alone (#61, review of #63)
_PHRASE_CLOSERS = JOINERS

CLASSES = ("numbers", "dates", "names", "qualifiers", "negation", "comparison", "symbols", "time bounds", "fractions",
           "hedges")

_WORD = r"(?<![A-Za-z0-9_'’])%s(?![A-Za-z0-9_'’])"
_FIGURE = re.compile(r"(?P<pre>[€$£])?(?P<num>(?<![A-Za-z0-9.,])[0-9]+(?:[.,][0-9]+)*(?:(?:st|nd|rd|th)(?![A-Za-z0-9]))?)"
                     r"(?:(?P<post>%|(?:\s?[×x](?![A-Za-z0-9]))|(?:\s?(?:ms|s|GB|MB|credits|tokens)(?![A-Za-z0-9]))))?")
_NUMBER_WORD = re.compile(_WORD % ("(" + "|".join(NUMBER_WORDS) + ")"), re.I)
_MONTH = re.compile(_WORD % ("(" + "|".join(MONTHS) + ")"))
# a word with a capital, read from the start of the word (the same boundary as _WORD), so macOS is "macOS", never "OS"
_CAP = re.compile(r"(?<![A-Za-z0-9_'’])[a-z]*[A-Z][A-Za-z0-9’'-]*")
_SENTENCE_END = re.compile(r"[.!?:;]\s*$")
_NT = re.compile(r"[A-Za-z]+n[’']t(?![A-Za-z])", re.I)


def norm(text):
    """The text with every run of whitespace one space, as the splitter's children are compared to it."""
    return " ".join(str(text).split())


def _phrase(words):
    return re.compile(_WORD % ("(?:" + "|".join(re.escape(w).replace(r"\ ", r"\s+") for w in words) + ")"), re.I)


_RE = {"qualifiers": _phrase(QUALIFIERS), "negation": _phrase(NEGATION), "comparison": _phrase(COMPARISON),
       "time bounds": _phrase(TIME_BOUNDS), "fractions": _phrase(FRACTIONS), "hedges": _phrase(HEDGES)}

# the words of a claim: letters and digits, with an inner ' ’ . , kept (doesn't, 99.9, 1,000); punctuation is no word
_TOKEN = re.compile(r"[^\W_]+(?:['’.,][^\W_]+)*")
# A fact may end with a qualifier that stands after its noun ("for admins only", "ranked first", "fixed them all", "is
# supported fully") or with a comparison word ("costs less", "is higher"), but only when the claim closes the phrase
# there: in the claim, the word at that place is followed by the end, punctuation or a joiner. "checks all modules" and
# "uses less memory" cut there leave the fact dangling. "than" and every other limiting word at the end always do.
MAY_END = ("only", "first", "all", "fully")
COMPARISON_END = tuple(w for w in COMPARISON if w != "than")
_CLOSABLE_WORDS = MAY_END + COMPARISON_END
_LIMITING = sorted((w for w in QUALIFIERS + NEGATION + COMPARISON + TIME_BOUNDS + FRACTIONS + HEDGES
                    if w not in _CLOSABLE_WORDS), key=len, reverse=True)
_DANGLING = re.compile(_WORD % ("(" + "|".join(re.escape(w).replace(r"\ ", r"\s+") for w in _LIMITING) + ")") + r"[\W_]*$", re.I)
_CLOSABLE = re.compile(_WORD % ("(" + "|".join(_CLOSABLE_WORDS) + ")") + r"[\W_]*$", re.I)
_CLOSES = ".,;:!?"
_NT_END = re.compile(r"[A-Za-z]+n[’']t[\W_]*$", re.I)

# "May" is the month or the hedge. Lower-case "may" is always the hedge. A capitalised "May" is the month when a day
# number or a year follows it, or one of these words comes before it; otherwise ("May ship in March") the hedge.
MONTH_BEFORE = ("in", "on", "by", "since", "until", "before", "after", "of", "from", "to", "during")
_DAY_OR_YEAR = re.compile(r"\s+(?:[0-9]{1,2}(?:st|nd|rd|th)?|(?:19|20)[0-9]{2})(?![A-Za-z0-9])")
_PREV_WORD = re.compile(r"([A-Za-z]+)[^A-Za-z]*$")
# "by" is a time bound only before a month, a year, a weekday, a day and month, or "the end": "ships by March",
# "by 2027", "by Friday", "by 30 June", "by the end of May". "cut cost by 10%" and "signed by the witness" are not time.
_MONTHS_RX = "|".join(MONTHS)
_BY_TIME = re.compile(r"\s+(?:the\s+end\b|(?:%s)(?![A-Za-z])|(?:Mon|Tues|Wednes|Thurs|Fri|Satur|Sun)day(?![A-Za-z])"
                      r"|(?:19|20)[0-9]{2}(?![0-9])|[0-9]{1,2}(?:st|nd|rd|th)?\s+(?:%s)(?![A-Za-z]))" % (_MONTHS_RX, _MONTHS_RX))


def _may_is_month(text, start, end):
    """True when the word text[start:end] is "May" read as the month (see MONTH_BEFORE)."""
    if text[start:end] != "May":
        return False
    if _DAY_OR_YEAR.match(text, end):
        return True
    m = _PREV_WORD.search(text[:start])
    return bool(m and m.group(1).lower() in MONTH_BEFORE)


def _by_is_time(text, end):
    """True when the "by" that ends at text[end] is a time bound."""
    return _BY_TIME.match(text, end) is not None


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
        if m.group(1) == "May" and not _may_is_month(text, m.start(1), m.end(1)):
            continue  # the hedge, below
        found.append((m.start(), "dates", m.group(1), re.compile(_WORD % re.escape(m.group(1)))))
    for pos, word in _name_words(text):
        found.append((pos, "names", word, re.compile(_WORD % re.escape(word))))
    for cls, rx in _RE.items():
        for m in rx.finditer(text):
            word = norm(m.group(0)).lower()
            if word == "may" and _may_is_month(text, m.start(), m.end()):
                continue  # the month, above
            if word == "by" and not _by_is_time(text, m.end()):
                continue  # an ordinary word ("signed by"); a verbatim split still holds it as every word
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


def words(text):
    """The words of the text (see _TOKEN), in order."""
    return _TOKEN.findall(norm(text))


def stem(word):
    """A light English stem, four steps in order, no library: two forms of one word have equal stems.
    (1) plural: ies -> y, sses -> ss, es after s x z ch sh dropped, else a final s dropped (not ss, us, is);
    (2) ied -> y, else ed or ing dropped when 3 letters or more are left;
    (3) a final doubled consonant other than l, s, z undoubled;
    (4) one final e dropped.
    A word with a digit or a mark in it (S3, v2, 99.9) is only lower-cased. No prefix rule: support and supply, general and
    generate stay apart. Irregular forms (ran, built, wrote) and derived ones (secure, security) do not match."""
    w = word.lower()
    if not w.isalpha():
        return w
    if w.endswith("ies"):
        w = w[:-3] + "y"
    elif w.endswith("sses"):
        w = w[:-2]
    elif w.endswith("es") and w[:-2].endswith(("s", "x", "z", "ch", "sh")):
        w = w[:-2]
    elif w.endswith("s") and not w.endswith(("ss", "us", "is")):
        w = w[:-1]
    if w.endswith("ied"):
        w = w[:-3] + "y"
    elif w.endswith("ed") and len(w) - 2 >= 3:
        w = w[:-2]
    elif w.endswith("ing") and len(w) - 3 >= 3:
        w = w[:-3]
    if len(w) >= 2 and w[-1] == w[-2] and w[-1] not in "aeiou" and w[-1] not in "lsz":
        w = w[:-1]
    if w.endswith("e"):
        w = w[:-1]
    return w


# words of the claim a reviser's fact need not keep: they carry no content of their own. The class words (not, only, than,
# may ...) are NOT here: a hedge or an "only" that is dropped is still a drop.
STOP = ("a", "an", "the",
        "it", "its", "they", "them", "their", "we", "our", "us", "you", "your", "he", "she", "his", "her", "this", "these",
        "those", "there", "here", "who", "whom", "whose", "what",
        "is", "are", "was", "were", "be", "been", "being", "am", "has", "have", "had", "do", "does", "did") + JOINERS + (
        "in", "on", "at", "of", "for", "to", "from", "with", "into", "onto", "as", "via")


def content_words(text):
    """The words of the text that a reviser's facts must keep, in order and as written: every word (see words) except a
    STOP word and a lower-case token of 1 or 2 letters. A two-letter token in capitals (EU, US, UK, AI) is a content word.
    A token with a digit (S3, v2, X2, 30) is one too: the numbers class does not see the digit of a mixed token."""
    out = []
    for tok in words(text):
        if len(tok) == 2 and tok.isalpha() and tok.isupper():
            out.append(tok)
        elif tok.lower() not in STOP and not (len(tok) <= 2 and tok.isalpha() and tok.islower()):
            out.append(tok)
    return out


def unheld_content(parent, children):
    """The first content word of `parent` (as written) that the children hold fewer times than the parent has it, else
    None. Held means the same stem (see stem): tense and plural may change, a synonym is another word. A STOP word of a
    fact holds nothing: "of" never keeps "off", "us" never keeps "use"."""
    held = Counter(stem(w) for child in children for w in words(child) if w.lower() not in STOP)
    seen = Counter()
    for word in content_words(parent):
        key = stem(word)
        seen[key] += 1
        if seen[key] > held[key]:
            return word
    return None


def is_span(parent, child):
    """True when `child` is a span of `parent`: its text is in the parent's AND its words are a run of the parent's words,
    so it starts and ends on word boundaries ("5 seats" is no span of "15 seats", "ship" none of "ships")."""
    have, want = words(parent), words(child)
    if not want or norm(child) not in norm(parent):
        return False
    return any(have[i:i + len(want)] == want for i in range(len(have) - len(want) + 1))


def at_start(parent, text):
    """True when the words of `text` are the first words of `parent` (it starts where the claim starts)."""
    have, want = words(parent), words(text)
    return bool(want) and have[:len(want)] == want


def at_end(parent, text):
    """True when the words of `text` are the last words of `parent` (it ends where the claim ends)."""
    have, want = words(parent), words(text)
    return bool(want) and len(want) <= len(have) and have[len(have) - len(want):] == want


def opens_with_modifier(text):
    """The MODIFIERS word `text` opens with, else None."""
    first = words(text)[:1]
    return first[0].lower() if first and first[0].lower() in MODIFIERS else None


def _closed_in(parent, child):
    """True when every place of `child`'s span in `parent` is followed by the end of the parent, punctuation or a joiner.
    The place is found by the child's words as a run of the parent's words, never by searching for its last word."""
    text = norm(parent)
    toks = list(_TOKEN.finditer(text))
    have, want = [t.group(0) for t in toks], words(child)
    places = [i for i in range(len(have) - len(want) + 1) if want and have[i:i + len(want)] == want]
    if not places:
        return False
    for i in places:
        end = toks[i + len(want) - 1].end()
        rest = text[end:].lstrip()
        if not rest or rest[0] in _CLOSES:
            continue
        nxt = i + len(want)
        if nxt < len(toks) and not text[end:toks[nxt].start()].strip() and toks[nxt].group(0).lower() in _PHRASE_CLOSERS:
            continue
        return False
    return True


def dangling(children, parent=None):
    """The limiting word (a negation, qualifier, comparison, time bound, fraction or hedge) that a child ends on, else None.
    A child that ends on it hands the limit to whatever follows, so the fact it states is no longer what the claim says.
    A child may end with a MAY_END or COMPARISON_END word when, in `parent`, the claim closes the phrase there (_closed_in).
    With no parent (the reviser writes its own sentences) a MAY_END word may end a fact and a comparison word may not."""
    for child in children:
        text = norm(child)
        m = _DANGLING.search(text)
        if m and not (norm(m.group(1)).lower() == "may" and _may_is_month(text, m.start(1), m.end(1))):
            return norm(m.group(1)).lower()
        if _NT_END.search(text):
            return NEGATION_SUFFIX
        m = _CLOSABLE.search(text)
        if m:
            word = m.group(1).lower()
            if parent is None:
                if word in COMPARISON_END:
                    return word
            elif not _closed_in(parent, child):
                return word
    return None


def _unheld_word(parent, children, only=None):
    """The first word of `parent`, outside JOINERS (and inside `only` when given), that the children hold fewer times
    than the parent does."""
    held = Counter(w.lower() for child in children for w in words(child))
    seen = Counter()
    for word in words(parent):
        key = word.lower()
        if key in JOINERS or (only is not None and key not in only):
            continue
        seen[key] += 1
        if seen[key] > held[key]:
            return word
    return None


def dropped(parent, children, verbatim=False):
    """The first (word) of `parent` that the children do not hold, else None. A child holds an item when its own text
    matches it; a number is held as many times as the parent has it. verbatim=True (the splitter's children are spans of
    the parent) also wants every word of the parent outside JOINERS held, with multiplicity; the reviser's facts (its own
    sentences) want every NEVER_DROPPED word held, with multiplicity."""
    kids = [norm(c) for c in children]
    need = {}
    for _pos, cls, word, how in items(parent):
        key = (cls, word)
        if key not in need:
            need[key] = [how, 1]
        elif cls == "numbers":
            need[key][1] += 1
    for (cls, word), (how, count) in need.items():
        if sum(len(how.findall(k)) for k in kids) < (count if cls == "numbers" else 1):
            return word
    if verbatim:
        return _unheld_word(parent, children)
    return _unheld_word(parent, children, only=NEVER_DROPPED)


def _is_or(word):
    return word.lower() in NEVER_DROPPED


def cut_at_or(parent, children, verbatim=True):
    """The first child that states one side of an "or" of `parent` alone, else None (#61).
    verbatim=True (spans of the parent): a child that starts with "or", or whose span in the parent is followed by "or"
    at any of its places (found by the child's words as a run of the parent's words, never by a word search).
    Both paths: a child that ends on "or"; and for each "or" of the parent, the nearest word before and after it that is
    not a STOP word: a child that holds either one (by stem) must hold an "or" too (on the verbatim path this catches a
    child that starts right after the "or": "Windows servers" of "Linux or Windows servers")."""
    have = words(norm(parent))
    for child in children:
        want = words(child)
        if want and _is_or(want[-1]):
            return child
    if verbatim:
        for child in children:
            want = words(child)
            if want and _is_or(want[0]):
                return child
            for i in range(len(have) - len(want) + 1):
                nxt = i + len(want)
                if want and have[i:nxt] == want and nxt < len(have) and _is_or(have[nxt]):
                    return child
    near = set()
    for i, word in enumerate(have):
        if not _is_or(word):
            continue
        for side in (range(i - 1, -1, -1), range(i + 1, len(have))):
            for j in side:
                if have[j].lower() not in STOP and not _is_or(have[j]):
                    near.add(stem(have[j]))
                    break
    for child in children:
        ws = words(child)
        if any(_is_or(w) for w in ws):
            continue
        if near & {stem(w) for w in ws if w.lower() not in STOP}:
            return child
    return None
