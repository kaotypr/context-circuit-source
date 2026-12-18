# Grounding an intent and its open questions

An intent is written from what is known to be live, before detailed code
investigation. The agent asks the knowledge first: the production notes, what
each test environment adds, and any
[borrowed knowledge](borrowed-knowledge.md), each labelled with where it holds.

An intent grounded only in a test environment's truth describes a starting point
production does not have. So a task that builds on something not yet live names
the task or the environment it depends on, and delivery holds it until that is
there.

Where the outcome rests on a system design in the workspace's sources, the
intent may cite it. The intent still states its goal and criteria in its own
words, and planning reads real code rather than trusting the design.

## What the reading produces

A reading the knowledge contradicts, and one it cannot settle, are the same thing
from the intent's side: a decision the agent is not positioned to make. Filling
either with a quiet assumption is what approval exists to prevent, since the
person then approves an outcome whose real question never reached them.

So they become questions. An implementation question is not one of these; it
belongs to a plan, where code is being read. A question the request already
answers is applied without asking again.

## Numbered, stable, and answered in place

A person answers "1 yes, 3 the second one". That works only if numbers hold
still: an answered question keeps its number, and a later one takes the next
unused number.

Each question lists its few clear options and marks at most one as suggested.
"OK" accepts every suggestion, which is why a question without a good default
must not carry one. The CLI reads the questions to decide whether approval is
possible: one with neither an answer nor an accepted suggestion refuses it.

Success criteria say who checks each, the person or the agent. A person who sees
"you check" at approval is not surprised by being asked at the end.

A question that surfaces during planning returns to the intent when it bears on
the outcome. Changing the intent makes its approval stale.

Owner:

- `context-circuit-source@product/v3/skills/cc-task/SKILL.md` — how an intent is
  written, reviewed and approved.
- `context-circuit-source@internal/cc/ws/task.go` `Questions` — reading the
  questions, options and answers from the file.
- `context-circuit-source@internal/cc/app/knowledge.go` `ask` — selecting what
  bears on a question, by environment.
