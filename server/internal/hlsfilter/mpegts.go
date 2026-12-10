package hlsfilter

import (
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
)

const (
	tsPacketSize    = 188
	tsSyncByte      = 0x47
	streamTypeH264  = 0x1b
	streamTypeH265  = 0x24
	streamTypeMpeg  = 0x02
	probeRangeBytes = 32 * 1024
	maxVideoESBytes = 24 * 1024
)

// TsSegmentSignature 表示从单个 TS 切片前 32KB 解析出的首个视频 PTS 与编码 SPS 指纹。
type TsSegmentSignature struct {
	HasPTS   bool
	PTS      float64
	CodecSig string
}

// TsSegmentProbeFn 定义可注入的切片头部探测函数（便于测试）。
type TsSegmentProbeFn func(ctx context.Context, segURL string) *TsSegmentSignature

func findTsSyncOffset(data []byte) int {
	limit := len(data)
	if limit > tsPacketSize*2 {
		limit = tsPacketSize * 2
	}
	for i := 0; i < limit; i++ {
		if data[i] != tsSyncByte {
			continue
		}
		nextOk := i+tsPacketSize >= len(data) || data[i+tsPacketSize] == tsSyncByte
		thirdOk := i+tsPacketSize*2 >= len(data) || data[i+tsPacketSize*2] == tsSyncByte
		if nextOk && thirdOk {
			return i
		}
	}
	return -1
}

func parsePatForPmtPid(payload []byte) (int, bool) {
	if len(payload) < 13 {
		return 0, false
	}
	secStart := 1 + int(payload[0])
	if secStart+12 > len(payload) || payload[secStart] != 0x00 {
		return 0, false
	}
	secLen := (int(payload[secStart+1]&0x0f) << 8) | int(payload[secStart+2])
	loopStart := secStart + 8
	loopEnd := secStart + 3 + secLen - 4
	if loopEnd > len(payload) {
		loopEnd = len(payload)
	}
	for i := loopStart; i+4 <= loopEnd; i += 4 {
		progNum := (int(payload[i]) << 8) | int(payload[i+1])
		pid := (int(payload[i+2]&0x1f) << 8) | int(payload[i+3])
		if progNum != 0 {
			return pid, true
		}
	}
	return 0, false
}

func parsePmtForVideoPid(payload []byte) (videoPID int, streamType byte, ok bool) {
	if len(payload) < 17 {
		return 0, 0, false
	}
	secStart := 1 + int(payload[0])
	if secStart+12 > len(payload) || payload[secStart] != 0x02 {
		return 0, 0, false
	}
	secLen := (int(payload[secStart+1]&0x0f) << 8) | int(payload[secStart+2])
	progInfoLen := (int(payload[secStart+10]&0x0f) << 8) | int(payload[secStart+11])
	pos := secStart + 12 + progInfoLen
	loopEnd := secStart + 3 + secLen - 4
	if loopEnd > len(payload) {
		loopEnd = len(payload)
	}
	for pos+5 <= loopEnd {
		st := payload[pos]
		elemPID := (int(payload[pos+1]&0x1f) << 8) | int(payload[pos+2])
		esInfoLen := (int(payload[pos+3]&0x0f) << 8) | int(payload[pos+4])
		if st == streamTypeH264 || st == streamTypeH265 || st == streamTypeMpeg {
			return elemPID, st, true
		}
		pos += 5 + esInfoLen
	}
	return 0, 0, false
}

func parsePesHeader(payload []byte) (streamID byte, pts float64, hasPTS bool, esOffset int, ok bool) {
	if len(payload) < 9 || payload[0] != 0x00 || payload[1] != 0x00 || payload[2] != 0x01 {
		return 0, 0, false, 0, false
	}
	streamID = payload[3]
	ptsDtsFlags := (payload[7] >> 6) & 0x03
	esOffset = 9 + int(payload[8])
	if esOffset > len(payload) {
		return 0, 0, false, 0, false
	}
	if (ptsDtsFlags == 2 || ptsDtsFlags == 3) && len(payload) >= 14 {
		pts90k := int64(payload[9]&0x0e)<<29 |
			int64(payload[10])<<22 |
			int64(payload[11]&0xfe)<<14 |
			int64(payload[12])<<7 |
			int64(payload[13]>>1)
		pts = float64(pts90k) / 90000.0
		hasPTS = true
	}
	return streamID, pts, hasPTS, esOffset, true
}

func extractSpsFromVideoES(es []byte, streamType byte) string {
	for i := 0; i+4 < len(es); i++ {
		if es[i] != 0x00 || es[i+1] != 0x00 {
			continue
		}
		nalOffset := -1
		if es[i+2] == 0x01 {
			nalOffset = i + 3
		} else if i+4 < len(es) && es[i+2] == 0x00 && es[i+3] == 0x01 {
			nalOffset = i + 4
		}
		if nalOffset < 0 || nalOffset+2 >= len(es) {
			continue
		}
		nalHeader := es[nalOffset]
		isH265 := streamType == streamTypeH265
		isSPS := false
		if isH265 {
			isSPS = ((nalHeader >> 1) & 0x3f) == 33
		} else {
			isSPS = (nalHeader & 0x1f) == 7
		}
		if !isSPS {
			continue
		}
		bodyStart := nalOffset + 1
		if isH265 {
			bodyStart = nalOffset + 2
		}
		bodyEnd := bodyStart + 12
		if bodyEnd > len(es) {
			bodyEnd = len(es)
		}
		for k := bodyStart; k+2 < bodyEnd; k++ {
			if es[k] == 0x00 && es[k+1] == 0x00 && (es[k+2] == 0x01 || (k+3 < len(es) && es[k+2] == 0x00 && es[k+3] == 0x01)) {
				bodyEnd = k
				break
			}
		}
		if bodyEnd <= bodyStart {
			continue
		}
		prefix := "h264:"
		if isH265 {
			prefix = "h265:"
		}
		return prefix + hex.EncodeToString(es[bodyStart:bodyEnd])
	}
	return ""
}

// ParseMpegTsHeader 从 TS 切片前 32KB 数据解析首个视频 PTS 与 SPS 指纹。
func ParseMpegTsHeader(data []byte) TsSegmentSignature {
	syncOffset := findTsSyncOffset(data)
	if syncOffset < 0 {
		return TsSegmentSignature{}
	}

	pmtPID := -1
	videoPID := -1
	var videoStreamType byte
	hasFirstPTS := false
	firstPTS := 0.0
	esBuf := make([]byte, 0, 4096)

	for i := syncOffset; i+tsPacketSize <= len(data); i += tsPacketSize {
		if data[i] != tsSyncByte {
			continue
		}
		pusi := (data[i+1] & 0x40) != 0
		pid := (int(data[i+1]&0x1f) << 8) | int(data[i+2])
		afc := (data[i+3] >> 4) & 0x03
		if afc == 0 || afc == 2 {
			continue
		}

		payloadOffset := i + 4
		if afc == 3 {
			payloadOffset += 1 + int(data[i+4])
		}
		packetEnd := i + tsPacketSize
		if payloadOffset >= packetEnd {
			continue
		}
		payload := data[payloadOffset:packetEnd]

		if pid == 0x0000 && pusi && pmtPID < 0 {
			if found, ok := parsePatForPmtPid(payload); ok {
				pmtPID = found
			}
			continue
		}
		if pmtPID >= 0 && pid == pmtPID && pusi && videoPID < 0 {
			if vPID, st, ok := parsePmtForVideoPid(payload); ok {
				videoPID = vPID
				videoStreamType = st
			}
			continue
		}

		isKnownVideo := videoPID >= 0 && pid == videoPID
		var sliceToAppend []byte
		if pusi {
			streamID, pts, hasPTS, esOffset, ok := parsePesHeader(payload)
			if ok {
				isVideo := streamID >= 0xe0 && streamID <= 0xef
				if isKnownVideo || (videoPID < 0 && isVideo) {
					if videoPID < 0 && isVideo {
						videoPID = pid
					}
					if !hasFirstPTS && hasPTS {
						hasFirstPTS = true
						firstPTS = pts
					}
					if esOffset < len(payload) {
						sliceToAppend = payload[esOffset:]
					}
				}
			}
		} else if isKnownVideo {
			sliceToAppend = payload
		}

		if len(sliceToAppend) > 0 && len(esBuf) < maxVideoESBytes {
			remain := maxVideoESBytes - len(esBuf)
			if len(sliceToAppend) > remain {
				sliceToAppend = sliceToAppend[:remain]
			}
			esBuf = append(esBuf, sliceToAppend...)
		}
	}

	codecSig := ""
	if len(esBuf) > 0 {
		codecSig = extractSpsFromVideoES(esBuf, videoStreamType)
	}
	return TsSegmentSignature{
		HasPTS:   hasFirstPTS,
		PTS:      firstPTS,
		CodecSig: codecSig,
	}
}

func fetchTsSegmentSignatureWithClient(ctx context.Context, client *http.Client, segURL string) *TsSegmentSignature {
	if ctx.Err() != nil {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, segURL, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", probeRangeBytes-1))
	req.Header.Set("User-Agent", defaultBrowserUserAgent)
	req.Header.Set("Accept-Encoding", "identity")

	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, probeRangeBytes))
	if err != nil && len(data) == 0 {
		return nil
	}
	sig := ParseMpegTsHeader(data)
	return &sig
}
