**English** · [简体中文](Remote-Relay-with-frp-zh-CN)

# Remote Relay with frp

The relay is optional. Use it when Client and Server are separated by networks that block direct LAN access. LAN-only deployments keep relay disabled and need no frps host.

## Roles

- frps runs on a reachable relay host and authenticates frp clients with a token.
- IContext Server runs an frp STCP proxy for its local gateway.
- IContext Client runs an STCP visitor and binds the local visitor port to 127.0.0.1:27210.
- The STCP secret key must match between proxy and visitor. The frp token authenticates each frp control connection.

## 1. Prepare frps

Copy deploy/frp/frps.toml.example to the relay host and set a strong token. Keep the token out of source control and logs. The frps bind port is the port entered in Server relay settings; it is separate from the IContext gateway port 27200.

Example shape:

~~~toml
bindPort = 7000

[auth]
method = "token"
token = "replace-with-a-random-token"
~~~

Use the frp version and syntax installed on the relay host. Restrict the frps bind port with the host firewall to the expected Client and Server networks.

## 2. Configure Server

In Server relay settings, enable relay and provide:

- frps address and port.
- frp token.
- STCP secret key.
- Optional proxy name; the default is icontext-gateway.

Server publishes its local gateway through an STCP proxy. The proxy backend remains local to Server; it is not a public TCP listener.

## 3. Pair Client

Export a new .icontext-pair file after relay settings are complete. Import it into Client. The pairing file carries relay address, token, STCP secret, and proxy name so Client can create the matching STCP visitor.

When Server relay is disabled, export records relay.enabled: false and empty relay fields. Client then skips frp and uses LAN discovery or manual addresses.

## 4. Verify the path

1. Start frps and confirm its control connection accepts both IContext endpoints.
2. Start Server and check relay status is running.
3. Start Client and confirm the visitor binds 127.0.0.1:27210.
4. Confirm Client reports path relay only when LAN is unavailable or fails its health check.
5. Restore LAN reachability and verify the path manager upgrades to LAN, then drains old relay streams after five seconds of idleness.

## Security notes

STCP hides the backend from ordinary TCP scans, but token and secret-key strength still matters. Rotate both values by changing Server relay settings, regenerating the pairing file, and importing it into each Client. Do not put credentials in frps configuration committed to Git.
