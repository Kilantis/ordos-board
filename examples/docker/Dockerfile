FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates && \
    rm -rf /var/lib/apt/lists/*
COPY bin/ordos-board /opt/ordos-board/bin/
COPY LICENSE NOTICE THIRD_PARTY_NOTICES.txt /opt/ordos-board/
ENV PATH="/opt/ordos-board/bin:${PATH}"
RUN /opt/ordos-board/bin/ordos-board --version
WORKDIR /var/lib/ordos-board
ENTRYPOINT ["ordos-board"]
