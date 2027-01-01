---
title: Projects
sidebar_position: 4
---

# Projects

A project is the unit of tenancy: it has its own members, and to anyone else it does not exist.

## Platform admins

Platform admins create and delete projects, name their owners and give them memory, in the console under
**Platform → Projects** in the account menu. They are the emails in `platform_admins` of `coralspace.yaml`, or in
`CORALSPACE_PLATFORM_ADMINS=[ana@example.com, budi@example.com]`. A change counts once `serve` has restarted.

The role reaches no data: an admin sees every project's names, owners, memory quota and creation date, and nothing it
holds or runs. To work in a project, an admin must be its member.

## Memory quotas

A project's memory quota is what its running [runs](ingestions-and-transformations.md#runs) may take together. A run
counts with the memory that it may take, not with what it uses. Runs that do not fit wait, so a project with many runs
never holds up another.

- Platform admins set the quota when they create a project, and can change it. Members see it in the
  project's Settings, with how much is in use.
- All quotas together stay within `launcher.total_memory` of `coralspace.yaml`, 8 GiB unless set. So each project can
  always use all of its own. What one leaves idle is not lent to another.
- With a quota of 0, a project can set up everything but ingestions and transformations.
- A lower quota stops no running run. A queued one that takes more than the new quota fails.
- If the operator lowers `launcher.total_memory` below what is given, no quota can grow until they fit again.

## Names

| | Name | Display name |
|---|---|---|
| Used by | Clients | The console |
| Takes | 1 to 40 lowercase letters, digits and `_`, starting with a letter | 1 to 80 characters |
| Unique on the platform | Yes | No: the console shows the name beside it |
| Can change | Never | By the project's owners, in its Settings |

## Owners and members

- The first owner is named when the project is created. They must have signed in once.
- An admin can add an owner to any project, for example when its owners have left. A member becomes an owner.
- Owners add members, change their roles and remove them, under **Access → Members**. Members see the list.
- What each of them reaches: [Grants](grants.md).
- A user is added by their email, as owner or member, once they have signed in.
- A project keeps at least one owner. To leave, the last one makes another member an owner first.
- A change counts at the user's next request.
- A project that holds a [catalog](catalogs.md) cannot be deleted. Its owners delete its catalogs first.
- Deleting a project deletes its [connections](connections.md), [service accounts](service-accounts.md),
  [ingestions and transformations](ingestions-and-transformations.md) with their runs, and
  [registered storage](integrations/storage/s3.md). The files in that storage stay.
- The name of a deleted project can be used again.
