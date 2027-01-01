# A tool for the tests of the launcher. It keeps docs/run-contract.md and does what the parameter `after` says.
FROM alpine:3.23
COPY tool.sh /tool.sh
# The launcher must not follow it.
USER root
ENTRYPOINT ["sh", "/tool.sh"]
