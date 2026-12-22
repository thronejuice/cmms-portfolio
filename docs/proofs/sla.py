"""Proves rules about SLA clocks and machine times for every possible value, with the Z3 solver.

    pip install z3-solver==5.5.0.0 && python docs/proofs/sla.py

It models meter() and Meters() in api/internal/domain/sla.go and CorrectStop in api/internal/service/workorders.go.
It proves the model, not the Go code itself: the tests named in docs/INVARIANTS.md tie the two together.
"""
import sys
from z3 import And, BitVec, BitVecVal, If, Implies, Ints, Not, Or, Solver, sat, unsat

failed = False


def prove(name, assume, claim):
    global failed
    s = Solver()
    s.set("timeout", 60_000)
    s.add(assume)
    if s.check() != sat:
        failed = True
        return print(f"FAIL    {name}: the assumptions contradict each other")
    s.add(Not(claim))
    result = s.check()
    failed |= result != unsat
    print(f"{'proved ' if result == unsat else 'FAIL   '} {name}" + (f": {s.model()}" if result == sat else "" if result == unsat else ": gave up"))


# ---- thresholds. The limits are those that slaProblems accepts: at most 30 days, 1 <= warning < escalation <= 99.
MINUTE, MONTH = 60_000_000_000, 30 * 24 * 60
target, warn, escalate, e1, e2 = Ints("target warn escalate e1 e2")
sla = And(1 <= target, target <= MONTH, 1 <= warn, warn < escalate, escalate <= 99, 0 <= e1, e1 <= e2)
limit = target * MINUTE


def level(e):  # the order of the cases in meter() for a running clock
    return If(e >= limit, 3, If(e * 100 >= limit * escalate, 2, If(e * 100 >= limit * warn, 1, 0)))


prove("a running clock never goes back to a milder level", sla, level(e1) <= level(e2))
prove("each level starts exactly at its percentage", sla, And((level(e1) >= 1) == (e1 * 100 >= limit * warn), (level(e1) >= 2) == (e1 * 100 >= limit * escalate), (level(e1) == 3) == (e1 >= limit)))

t64, p64, e64 = BitVec("target", 64), BitVec("percent", 64), BitVec("elapsed", 64)
bound = BitVecVal(MONTH * MINUTE, 64)
prove("64-bit numbers never overflow where a percentage is compared",
      And(1 <= t64, t64 <= MONTH, 1 <= p64, p64 <= 99, 0 <= e64, e64 < t64 * MINUTE),
      And(t64 * MINUTE > 0, t64 * MINUTE <= bound, t64 * MINUTE * p64 > 0, t64 * MINUTE * p64 <= bound * 99, e64 * 100 >= 0, e64 * 100 < bound * 100))

# ---- pauses. Periods of one kind follow each other, which the workflow guarantees and the tests check.
s1, x1, s2, x2, p1, q1, p2, q2 = Ints("s1 x1 s2 x2 p1 q1 p2 q2")
lo, hi = lambda a, b: If(a < b, a, b), lambda a, b: If(a > b, a, b)
overlap = lambda a, b, c, d: hi(0, lo(b, d) - hi(a, c))
down = (x1 - s1) + (x2 - s2) - sum(overlap(a, b, c, d) for a, b in ((s1, x1), (s2, x2)) for c, d in ((p1, q1), (p2, q2)))
order = And(s1 <= x1, x1 <= s2, s2 <= x2, p1 <= q1, q1 <= p2, p2 <= q2)
prove("pauses never make the restoration time negative, nor longer than the failure", order, And(0 <= down, down <= (x1 - s1) + (x2 - s2)))

# ---- correcting the first stop. A machine reported as stopped has its first stop at the start of the first failure.
stop, end, new, reported, now = Ints("stop end new reported now")
inside = lambda a, b: Or(And(s1 <= a, b <= x1), And(s2 <= a, b <= x2))
base = And(s1 <= x1, x1 <= s2, s2 <= x2, x2 <= now, stop <= end, inside(stop, end))
prove("a corrected stop stays inside its failure, for a machine that was running when reported",
      And(base, reported == s1, new >= If(stop >= s2, s2, s1), new < end), inside(new, end))
prove("a corrected stop stays inside its failure, for a machine reported as stopped",
      And(base, stop == s1, x1 < s2, end <= x1, s1 <= reported, reported <= x1, new <= reported, new < end),
      And(new <= x1, x1 <= s2, end <= x1))

sys.exit(failed)
