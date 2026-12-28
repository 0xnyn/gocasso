"""Cases for graph.PyInt: texts for int()."""

import itertools
import json
import random

R = random.Random(3)
texts = ["", " ", "4", " 12\n", "+5", "-5", "- 5", "--5", "007", "1_000", "1__0", "_1", "1_", "+_1", "1.0", "1e3",
         "0x10", "\u0663", "\u0967\u0968", "\uff11_\u0661", "\u00b2", "\u2167", "\u30001\u00a0", "\x1c7\x1f", "\u200b1",
         "\U0001d7d9", "9" * 30, "-" + "9" * 30, "1" * 4300, "1" * 4301, "0" * 4301, "1_" * 4299 + "1", 'b"]', "+", "-0"]
bits = ["1", "0", "_", "-", "+", " ", "\t", "\u0664", "a", "\U0001fbf5"]
for n in (2, 3):
    texts += ["".join(c) for c in itertools.product(bits, repeat=n)] if n == 2 else [
        "".join(R.choice(bits) for _ in range(R.randint(3, 7))) for _ in range(500)]
for text in dict.fromkeys(texts):
    print(json.dumps({"kind": "value", "name": "int", "args": [text]}))
