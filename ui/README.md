# ordos-board interface

React interface connected to the ordos-board API. Setup and proxy configuration are in
[Interface development](../docs/development.md#interface-development); navigation and adapter conventions
are in [Frontend](../docs/frontend.md).

```sh
npm ci
npm run dev
npm run types
npm test
npm run build
```

Vite proxies `/api` to `http://127.0.0.1:8081`; override with `ORDOS_BOARD_SERVER`.
A server and account are required. Release packages embed the production interface.
The server's `interface` setting can override it with a directory of built files.

Tests in `src/testing` provide a fixed project and mocked HTTP responses. Those
fixtures are not a runtime data source or a backend implementation.
