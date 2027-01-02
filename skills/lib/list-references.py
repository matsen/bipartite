#!/usr/bin/env python3
"""List every word in a document that points at something else ('it', 'one', 'those', 'the other', ...), with its sentence.

list-references.py <file.html|.md|.tex|.txt>   ->   numbered list: line number, the words, the sentence
It only lists them. The unclear-reference-checker agent (or the author) decides for each one whether a reader can tell what it points at.
"""
import sys, re, html

WORDS = r"it|its|itself|they|them|their|one|ones|this|that|these|those|such|both|either|neither|each|another|others?|former|latter|same|here|there|so|does|do|did|rest|further|missed|closer|otherwise|instead|without"
# shortened names: "the test" when there are several tests, "the condition" when none was named
SHORT = r"(?:the|these|those) (?:first |second |third |last |previous |above )?(?:test|rule|condition|fit|step|method|approach|result|case|value|difference|effect|problem|change|issue|threshold|limit|process|option|version|comparison|paragraph|model|set|data)s?"
# words that are often not references: keep only the uses that stand alone or follow 'the'
SKIP = [r"\b(that|so) (?=(is|are|was|were|has|have|the|a|an|we|it|they)\b)(?<=\w )", r"\bso that\b", r"\bdo(es)? not\b", r"\bdid not\b", r"\bthere (is|are|was|were)\b", r"\beach (?=[a-z])"]

def blank(m):  # replace by the same number of newlines, so line numbers stay right
    return "\n" * m.group(0).count("\n") + " "

def main():
    fn = sys.argv[1]
    t = open(fn, encoding="utf-8").read()
    if re.search(r"\.html?$", fn):
        t = re.sub(r"<(style|script|svg|head)\b.*?</\1>|<!--.*?-->", blank, t, flags=re.S | re.I)
        t = re.sub(r"</(p|li|h\d|td|th|tr|figcaption|div)>", "\x00", t, flags=re.I)  # end of a block ends a sentence
        t = html.unescape(re.sub(r"<[^>]*>", blank, t))
    elif fn.endswith(".md"):
        t = re.sub(r"```.*?```", blank, t, flags=re.S)
        t = re.sub(r"\n[ \t]*\n|\n(?=[-*#|] ?)", lambda m: "\x00" + m.group(0), t)
    elif fn.endswith(".tex"):
        t = re.sub(r"(?<!\\)%.*", "", t)
        t = re.sub(r"\n[ \t]*\n", lambda m: "\x00" + m.group(0), t)
    n, pos = 0, 0
    for s in re.split(r"(?<=[.?!:])(?=\s)|\x00", t):
        start = t.index(s, pos); pos = start + len(s)
        line = t.count("\n", 0, start + len(s) - len(s.lstrip())) + 1
        text = " ".join(s.split())
        masked = text
        for p in SKIP:
            masked = re.sub(p, lambda m: "~" * len(m.group(0)), masked, flags=re.I)
        hits = re.findall(r"\b(?:the |any |no |only )?(?:%s)\b" % WORDS, masked, flags=re.I)
        hits += re.findall(r"\b%s\b(?! (?:of|that|which|in|for|from|with|to)\b)" % SHORT, text, flags=re.I)
        if hits:
            n += 1
            print("%d. line %d [%s] %s" % (n, line, ", ".join(hits), text))

main()
