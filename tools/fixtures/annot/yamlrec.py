import sys,io,json,random,gzip,glob,datetime,yaml
class F(io.StringIO): name='<file>'
def bad(v,path=()):
    if isinstance(v,dict): return any(not isinstance(k,str) or bad(k) for k in v) or any(bad(x) for x in v.values())
    if isinstance(v,list): return any(bad(x) for x in v)
    if isinstance(v,str): return any(0xd800<=ord(c)<0xe000 for c in v)
    return not(v is None or isinstance(v,(bool,int,float)))
def run(src):
    try: v=yaml.safe_load(F(src))
    except yaml.YAMLError as e: return {"src":src,"err":str(e)}
    except Exception as e: return {"src":src,"crash":type(e).__name__}
    try: b=bad(v)
    except RecursionError: b=True
    if b: return {"src":src,"unsupported":True}
    return {"src":src,"repr":repr(v)}
SN='''a: 1|a: [1, 2.5, true, ~]|- a\n- b: c\n  d: e\n-\n- - x\n  - y|a: 'it''s'|a: "x\\ty\\u00e9\\x41\\U0001F600"|a: "l1\n  l2\n\n  l3"|a: 'l1\n  l2\n\n  l3'|a: b: c|a:\tb|a: |\n  x\n   y\n\n  z\nb: >\n  p\n  q\n\n   r\n  s\n|a: |+\n  x\n\n|a: |-\n  x\n|a: >2-\n    x\n   y\n|yes: 1|"yes": no|on: x|1: x|a: 010|a: 0o10|a: 0x1F|a: 0b101|a: 1_000|a: 1:30|a: 1:30.5|a: 1e3|a: 1.0e+3|a: 1.e3|a: .5|a: -.inf|a: .NaN|a: +12|a: -0|a: -0.0|a: 099|a: 99999999999999999999|a: 2020-01-01|a: 2020-1-1|a: 2020-01-01 10:00:00Z|a: "2020-01-01"|a: null|a:|a: ''|~|# only a comment|---\na: 1\n---\nb: 2|---\na: 1\n...|...|--- x|---|--- \n...\n---|%YAML 1.1\n---\na: 1|%YAML 2.0\n---\na|%TAG ! tag:x,2000:\n--- !foo\na|%FOO bar\n---\na|a: &x {k: v}\nb: *x|a: &x {k: v}\nb:\n  <<: *x\n  m: n|b:\n  <<: [{a: 1, b: 2}, {a: 3, c: 4}]\n  b: 5|<<: 3|<<: [1]|a: <<|a: =|=: a|a: *u|a: &x 1\nb: &x 2|&x [*x]|&x {a: *x}|a: !!str 5|a: !!int "5"|a: !!int x|a: !!float 5|a: !!float 1e3|a: !!bool yes|a: !!bool x|a: !!null x|a: !!binary aGk=|a: !!set {x, y}|a: !!omap [x: 1]|a: !foo 1|a: !!seq {a: 1}|a: !!map [1]|a: !!str [1]|a: ! 12|a: ! "12"|a: !<tag:yaml.org,2002:str> 12|a: !u!x 1|a: !!|a: !|a: {b, c: d, e: }|a: [b: c, d, ? e : f, ? g]|a: {? b : c, ? d}|{a: 1, b: [x, y,], }|[a, , b]|[a b|{a: b|[a]]|a: [a\n  b, c]|a: {x:y, z: "q"}|a: {x:, y: 1}|{"a":1}|["a":1]|a: "x|a: 'x|a: "\\q"|a: "\\x4"|a: "a\\\n   b"|a: "\\ud83d"|a: "\\UFFFFFFFF"|a: @x|a: `x|a: %x|a: x#y|a: x #y|a: #y|a: -|a: - b|- a\nb: c|a: b\n c: d|a: b\n  c|a\nb: c|a: 1\n b: 2|a:\n- x\n- y\nb: z|a:\n  - x\n - y|? a\n: b|? a\n? b|? [a, b]\n: c|[a, b]: c|{a: b}: c|a: ?x|a: :x|:x: y|a:b|a:b: c|http://x: 1|a: http://x|a: x: |"a" b: 1|"a": b|'a': b|"a"\n: b|a: "b" c|a: b\ta|a: b\n---\n|a: 'b\n--- c'|aws_x.y["k"]: {}|"aws_x.y[\\"k\\"]": {}|aws_x.y[0]~1: {label: L}|a: x -> y|a: "x -> y"|x -> y: l|a: \u2028b|a: "b\u2028 c"|a: \x85b|\ufeffa: b|a: \x07|a: é|é: ü|a: b\r\nc: d\r\n|a: b\rc: d|a: *|a: &|*a : b|&a a: b|&a a: *a|? &a a\n: *a|- &a\n- *a|- &a a\n- *a : b|- !!str\n- a|a: !!str|a: ~\nb: ~|a: {}|a: []|[]|{}|"x"|x|12|true|a: 1\na: 2|a: 1\nb: 2\na: 3|#c\na: 1 # d\n#e\n|\ta: 1|a:\n\tb: 1|a: |x|a: | # c\n  x|a: |0\n x|a: |\n    x\n  y\n|a: |\n\n   x\n|a: >\n  x\n\n\n  y\n   z\n  w|- |\n a\n- b|a: "\\  x"|a: "  x  "|a: '  x  \n  y  '|a:   x  y  |a: x\n\n  y|a: x\n\n\n  y\nb: 1|- - - x|- a: b\n  c: d\n- e: f|- ? a|a: Yes|a: y|a: N|a: NO|a: Null|a: nULL|a: TRUE|a: tRue|a: 1.2.3|a: 0.2|format: 0.3|a: 1,000|a: 12e03|a: 0_|a: 0b_|a: 0x_|a: -0x1F|a: -010|a: 190:20:30|a: -1:30|a: 1:60|a: 1__2|a: _1|a: +.5|a: .5e+3|a: ._1|a: 1._|a: 685.230_15e+03|a: 1.5e+400'''.split('|')
# rejoin snippets where | was literal
S=[]
i=0
raw=SN
while i<len(raw):
    x=raw[i]
    while x.endswith(': ') and i+1<len(raw) and (raw[i+1][:1] in '\n+-x' ) and x.strip() in('a:','- ','-'):
        i+=1; x+='|'+raw[i]
        break
    S.append(x); i+=1
S+=["- |\n a\n- b","a: |\n  x\n   y\n\n  z\nb: >\n  p\n  q\n\n   r\n  s\n","a: |+\n  x\n\n","a: |-\n  x\n","a: | # c\n  x","a: |0\n x","a: |\n    x\n  y\n","a: |x","a: |1\n  x\n","a: |+1\n  x\n\n\nb: c", "k: "+"x"*1100, "x"*1100+": 1", "["+"x"*1100+": 1]","? "+"x"*1100+"\n: 1","["*150+"]"*150,"x: !<%74ag:yaml.org,2002:str> 5","x: !<%ff> 5","x: !<%g> 5",'x: "\\_\\N\\L\\P\\0\\e\\a\\b\\v\\f\\r\\/"']
FILES=sorted(glob.glob('reference/terravision-0.60/**/*.yml',recursive=True)+glob.glob('reference/terravision-0.60/**/*.yaml',recursive=True))
TX=[open(f,encoding='utf-8').read() for f in FILES]
seed,n,mode,out=int(sys.argv[1]),int(sys.argv[2]),sys.argv[3],sys.argv[4]
r=random.Random(seed)
AT=['a','b','k1',' ','  ','\n','\n  ','\n ','\n    ',': ',':','- ','-','? ','?',', ',',','[',']','{','}','"',"'",'#',' #c','|','>','|-','>+','&x ','*x','!','!!str ','!!int ','<<','~','null','yes','12','1.5','010','-1','"q\\n"',"'s'",'\\','---','\n---\n','\n...\n','%','@','\t','é','->',' -> ','a.b["k"]','x~1','=','1:30','\u2028','\r\n','<<: ','<<: *x','a: ','b: ','\na: ','\nb: ','\n- ','\n  - ','\n  c: ']
def gen():
    m=r.random()
    if m<.5: return ''.join(r.choice(AT) for _ in range(r.randint(1,14)))
    s=r.choice(S)
    if m<.6: s='\n'.join([s,r.choice(S)])
    if m>.95:
        ls=r.choice(TX).split('\n'); k=r.randrange(len(ls)); s='\n'.join(ls[k:k+r.randint(1,12)])
    for _ in range(r.randint(1,3)):
        i=r.randrange(len(s)+1)
        c=r.random()
        if c<.5: s=s[:i]+r.choice(AT)+s[i:]
        elif c<.8: s=s[:i]+s[i+r.randint(1,3):]
        else:
            j=r.randrange(len(s)+1); s=s[:i]+s[min(i,j):max(i,j)][:6]+s[i:]
    return s
srcs=[]
if mode!='fuzz': srcs+=S+TX
srcs+=[gen() for _ in range(n)]
from collections import Counter
C=Counter()
with (gzip.GzipFile(out,'wb',mtime=0) if out.endswith('gz') else open(out,'wb')) as f:
    for s in dict.fromkeys(srcs):
        d=run(s); C[[k for k in d if k!='src'][0]]+=1
        f.write((json.dumps(d)+'\n').encode())
print(C,len(TX))
