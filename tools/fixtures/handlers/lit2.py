import json,itertools,random
r=random.Random(9)
seen=set()
bits=["1","\\\n"," ","\n","#c\n","#c","[","]","(1,)","{(1,(2,)):3}","\f","\t",","]
for n in range(1,6):
    combos=list(itertools.product(bits,repeat=n))
    for c in (combos if len(combos)<2500 else r.sample(combos,2500)):
        t="".join(c)
        if t not in seen: seen.add(t); print(json.dumps({"kind":"value","name":"literal_eval","args":[t]}))
