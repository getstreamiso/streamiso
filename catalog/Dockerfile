# syntax=docker/dockerfile:1
# Built from the repository root (see the catalog service in docker-compose.yml).

# The web page, from its repository (github.com/getstreamiso/streamiso-web): type-checked, tested and bundled
FROM node:22-alpine AS web
ARG WEB_REF=master
ADD https://github.com/getstreamiso/streamiso-web.git#${WEB_REF} /web
WORKDIR /web
RUN npm ci --no-audit --no-fund && npm run build

# ffmpeg for the chapters' thumbnails and the openings' and credits' sound, built with only what they need: reading
# an MPEG program stream (a piece of a DVD's video), decoding MPEG-1/2 video and the DVD's sound (AC-3, MPEG audio,
# LPCM), picking and scaling a frame, writing a JPEG or plain samples. Static, a few MB.
FROM alpine:3.23 AS ffmpeg
RUN apk add --no-cache build-base nasm curl xz
ARG FFMPEG=8.0.1
RUN curl -fsSL https://ffmpeg.org/releases/ffmpeg-$FFMPEG.tar.xz | tar -xJ -C /tmp
WORKDIR /tmp/ffmpeg-$FFMPEG
RUN ./configure --prefix=/opt/ffmpeg --disable-everything --disable-autodetect --disable-doc --disable-network \
      --disable-ffprobe --disable-ffplay --disable-avdevice --enable-small \
      --enable-static --disable-shared --extra-ldflags=-static --pkg-config-flags=--static \
      --enable-protocol=pipe,file --enable-demuxer=mpegps,mpegvideo --enable-parser=mpegvideo,ac3,mpegaudio \
      --enable-decoder=mpeg2video,mpeg1video,ac3,mp2,pcm_dvd --enable-encoder=mjpeg,pcm_s16le \
      --enable-muxer=image2,mjpeg,image2pipe,pcm_s16le \
      --enable-filter=buffer,buffersink,format,null,scale,setsar,thumbnail,yadif,select,abuffer,abuffersink,aformat,aresample,anull \
 && make -j"$(nproc)" && make install && strip /opt/ffmpeg/bin/ffmpeg

# The service
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY catalog/go.mod catalog/go.sum ./
RUN go mod download
COPY catalog/cmd ./cmd
COPY catalog/internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /catalog ./cmd/catalog

FROM alpine:3.23

# HTTPS certificates for TMDB, MusicBrainz and the Cover Art Archive
RUN apk add --no-cache ca-certificates
WORKDIR /app
COPY --from=ffmpeg /opt/ffmpeg/bin/ffmpeg /usr/local/bin/ffmpeg
COPY --from=build /catalog /app/catalog
COPY --from=web /web/dist ./static

EXPOSE 8080
CMD ["/app/catalog"]
