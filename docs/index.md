## Banter Bus

This document contains documentation relevant to the Banter Bus project. Including keep track of new ideas/improvements.
Also includes documenting the API and the state machine for the game.

## Admin API & authentication

Question and group management lives under `/admin` and requires a bearer token or a session
cookie. `GET /question` stays read-only for the game client.

| Method | Path | Permission |
| --- | --- | --- |
| GET | `/question` | any authenticated user |
| GET / POST | `/admin/questions` | `questions:read` / `questions:write` |
| GET / PUT / DELETE | `/admin/questions/{id}` | `questions:read` / `questions:write` |
| PUT / DELETE | `/admin/questions/{id}/translations/{locale}` | `questions:write` |
| POST | `/admin/questions/{id}/enable` \| `/disable` | `questions:write` |
| GET / POST | `/admin/groups` | `groups:read` / `groups:write` |
| PUT / DELETE | `/admin/groups/{id}` | `groups:write` |

Permissions come from the token's `groups` claim (`BANTERBUS_JWT_GROUPS_CLAIM`) mapped through
`BANTERBUS_ROLE_MAP`, for example:

```sh
export BANTERBUS_ROLE_MAP='{"editors":["questions:read","questions:write","groups:read","groups:write"]}'
```

`questions:write` implies `questions:read` (likewise for groups). Membership of
`BANTERBUS_JWT_ADMIN_GROUP` (default `admin`) grants every permission.

Permissions can also come from the token's OAuth `scope` claim: each granted
scope is treated as a literal permission (`questions:read`, `questions:write`,
`groups:read`, `groups:write`), so an idP such as PocketID can authorise access
by issuing those scopes directly. Group- and scope-derived permissions are
combined.

### Browser login

When `BANTERBUS_OIDC_ISSUER_URL` is set the app runs the OIDC authorization-code flow at
`GET /login`, `GET /callback` and `GET /logout`, storing tokens in HttpOnly cookies
(`access_token`, `refresh_token`). `BANTERBUS_OIDC_CLIENT_ID` and
`BANTERBUS_OIDC_CLIENT_SECRET` are required. Without an issuer configured only bearer
tokens are accepted.

Locally, `task dev` starts `mock-oauth2-server` (compose profile `test`) and the dev shell
exports the OIDC settings. Open <http://localhost:8381/login> and sign in with username
`admin` for full access, or any other username for a read-only viewer
(`BANTERBUS_ROLE_MAP` maps `viewer` to the read permissions).

## Future Improvements

### CI

At the moment we don't promote images from dev to prod. We just rebuild the images on main branch, as the Nix
docker build is immutable. We could potentially solve this to save some time to deploy, by re-tagging a dev image.
Then we would need to tag them using a commit. By since we squash and merge we lose the commit. So we need to use
the GitLab API to fetch commit from the MR. Then get the latest commit from that MR, use that to get an image to
re-tag.
