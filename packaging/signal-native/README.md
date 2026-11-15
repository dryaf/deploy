# Go/libsignal runtime

Build and test with `make test-signal-native`. This directory supplies the small
command overlay and exact upstream input lock; the build runs in an isolated
SDK source tree and produces a separate CGO executable. The ordinary Deploy
module does not import the SDK or libsignal.

See [architecture, build and state rules](../../docs/design/signal-native.md) and
the [Signal worker guide](../../docs/workers/signal.md). Real account linking and
provider qualification belong to the operator's live tests.
