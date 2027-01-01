---
title: Projects
sidebar_position: 4
---

# Projects

A project is the unit of tenancy: it has its own members, and to anyone else it does not exist.

## Platform admins

Platform admins create and delete projects and name their owners, in the console under **Platform → Projects** in the
account menu. They are the emails in `platform_admins` of `coralspace.yaml`, or in
`CORALSPACE_PLATFORM_ADMINS=[ana@example.com, budi@example.com]`. A change counts once `serve` has restarted.

The role reaches no data: an admin sees every project's names, owners and creation date, and nothing it holds. To work
in a project, an admin must be its member.

## Names

| | Name | Display name |
|---|---|---|
| Used by | Clients | The console |
| Takes | 1 to 40 lowercase letters, digits and `_`, starting with a letter | 1 to 80 characters |
| Unique on the platform | Yes | Yes, whatever the case |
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
