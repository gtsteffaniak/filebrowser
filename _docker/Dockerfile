# syntax=docker/dockerfile:1.4
ARG FILEBROWSER_BASE=gtstef/filebrowser:testing-slim
FROM gtstef/ffmpeg:9.1 AS ffmpeg
FROM ${FILEBROWSER_BASE}
USER root
COPY --from=ffmpeg [ "/ffmpeg", "/ffprobe", "/usr/local/bin/" ]
ENV FILEBROWSER_FFMPEG_PATH="/usr/local/bin/"
USER filebrowser
RUN [ "ffmpeg", "-version" ]
RUN [ "ffprobe", "-version" ]
