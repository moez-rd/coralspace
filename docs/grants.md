---
title: Grants
sidebar_position: 6
---

# Grants

[Owners](projects.md#owners-and-members) read and change everything in their project. A member reaches only what grants
give them. Owners give and take grants, in the console under **Access → Grants**.

A grant gives one member a level on one object:

| | |
|---|---|
| Level | `read`, or `write`, which reads too |
| Object | A catalog (`lake`), a namespace (`lake.raw`) or a table (`lake.raw.orders`), and all it holds, also what is made later |

- **By name.** The object need not exist yet: the grant waits, and works once something has the name. The list marks
  such grants.
- A member has one grant on an object. Given again, it changes its level.
- Of several grants that cover an object, the widest counts. None takes access away.
- A change counts at the member's next request.

## What a member sees

- What they may not read looks like what does not exist: it is in no list, and its name is not found.
- A catalog or namespace shows as soon as they may read something in it, and shows only that.
- What they may read but not change is refused as forbidden.
- Of the grants, they see those on what they may read, also on a catalog's page, so they know who else reaches it.

## When a grant goes

- Removing a member from the project takes their grants.
- Deleting a catalog takes the grants on it and on all it held, so a new catalog of that name starts without any.
