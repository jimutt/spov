package server

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jimutt/spov/internal/jobs"
)

// The images a person's message may carry, decoded. The browser checks
// the same numbers first (web/src/lib/attachments.ts).
//
// @decision(DL-204)
const (
	MaxMessageImages      = 4
	MaxMessageImageBytes  = 10 << 20
	MaxMessageImagesBytes = 20 << 20
	// MaxImageNameBytes bounds an image's name as the caller gives it.
	MaxImageNameBytes = 255
	// MaxMessageBodyBytes bounds a send's body: the images as base64,
	// the JSON around them and the text.
	MaxMessageBodyBytes = 28 << 20
	// ImageSendsPerUser and ImageSendsPerReplica bound the sends with
	// images being served at once.
	ImageSendsPerUser    = 2
	ImageSendsPerReplica = 8
	// ImagePromptTimeout is a send with images' whole prompt call.
	ImagePromptTimeout = 2 * time.Minute
	// imageSendRetryAfter is what a refusal by the in-flight count says
	// to wait.
	imageSendRetryAfter = 5 * time.Second
)

// SteerImage is one image a message carries.
//
// @decision(DL-204)
type SteerImage struct {
	Name string `json:"name,omitempty" maxLength:"255" doc:"The file's name; omitted, the server names it"`
	Data string `json:"data" minLength:"1" doc:"The file's bytes, standard base64; PNG, JPEG, GIF or WebP"`
}

// ErrTooManyImageSends is a send with images past the in-flight count,
// the user's or the replica's. A 429.
//
// @decision(DL-204)
var ErrTooManyImageSends = errors.New("server: too many messages with images are being sent at once; try again shortly")

// ErrImagesOnAResume is a resume's message with images. A 422.
//
// @decision(DL-204)
var ErrImagesOnAResume = fmt.Errorf("%w: a resume's message cannot carry images; send them once the session runs", ErrInvalidRequest)

// messageImage is one checked image: its type read from its bytes, its
// name and its base64 as sent.
type messageImage struct {
	name, mime, data string
}

// imageExtensions name an image the caller did not name.
var imageExtensions = map[string]string{
	"image/png": "png", "image/jpeg": "jpg", "image/gif": "gif", "image/webp": "webp",
}

// validImages decodes and checks a message's images, typing each from
// its bytes. A refusal names the file.
//
// @decision(DL-204)
func validImages(images []SteerImage) ([]messageImage, error) {
	if len(images) > MaxMessageImages {
		return nil, fmt.Errorf("%w: a message carries at most %d images, not %d", ErrInvalidRequest, MaxMessageImages, len(images))
	}
	out := make([]messageImage, 0, len(images))
	total := 0
	for i, img := range images {
		name := img.Name
		if name != "" {
			if err := imageName(name); err != nil {
				return nil, err
			}
		}
		label := name
		if label == "" {
			label = "image " + strconv.Itoa(i+1)
		}
		// The decoded size is known from the length before any decoding.
		if base64.StdEncoding.DecodedLen(len(img.Data)) > MaxMessageImageBytes+2 {
			return nil, fmt.Errorf("%w: %s is over %d MiB", ErrInvalidRequest, label, MaxMessageImageBytes>>20)
		}
		raw, err := base64.StdEncoding.DecodeString(img.Data)
		if err != nil {
			return nil, fmt.Errorf("%w: %s is not standard base64", ErrInvalidRequest, label)
		}
		if len(raw) > MaxMessageImageBytes {
			return nil, fmt.Errorf("%w: %s is over %d MiB", ErrInvalidRequest, label, MaxMessageImageBytes>>20)
		}
		total += len(raw)
		if total > MaxMessageImagesBytes {
			return nil, fmt.Errorf("%w: the images are over %d MiB together", ErrInvalidRequest, MaxMessageImagesBytes>>20)
		}
		mime := jobs.ImageType(raw)
		if mime == "" {
			return nil, fmt.Errorf("%w: %s is not a PNG, JPEG, GIF or WebP image", ErrInvalidRequest, label)
		}
		if name == "" {
			name = "image-" + strconv.Itoa(i+1) + "." + imageExtensions[mime]
		}
		out = append(out, messageImage{name: name, mime: mime, data: base64.StdEncoding.EncodeToString(raw)})
	}
	return out, nil
}

// imageName refuses a name that is too long, names a path or holds a
// control or format character.
func imageName(name string) error {
	if len(name) > MaxImageNameBytes || !utf8.ValidString(name) {
		return fmt.Errorf("%w: an image's name is at most %d bytes of text", ErrInvalidRequest, MaxImageNameBytes)
	}
	for _, r := range name {
		if r == '/' || r == '\\' || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return fmt.Errorf("%w: an image's name holds no slash, backslash or control character", ErrInvalidRequest)
		}
	}
	return nil
}

// imageFiles is a message's images as the prompt's files: a data: URL
// and the name, nothing else.
//
// @decision(DL-204)
func imageFiles(images []messageImage) []map[string]any {
	files := make([]map[string]any, 0, len(images))
	for _, img := range images {
		files = append(files, map[string]any{"uri": "data:" + img.mime + ";base64," + img.data, "name": img.name})
	}
	return files
}

// mintMessageID mints a message id as the browser does
// (newMessageID in web/src/lib/steer.ts): the prefix, the milliseconds
// in hex, then fourteen random characters.
//
// @decision(DL-204) @decision(DL-059)
func mintMessageID(now time.Time) string {
	const alphabet = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	var b strings.Builder
	b.WriteString(MessageIDPrefix)
	ms := max(now.UnixMilli(), 0)
	fmt.Fprintf(&b, "%012x", ms)
	for range 14 {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			n = big.NewInt(0)
		}
		b.WriteByte(alphabet[n.Int64()])
	}
	return b.String()
}

// imageSends counts the sends with images being served, per user and on
// this replica.
//
// @decision(DL-204)
type imageSends struct {
	mu            sync.Mutex
	perUser       int
	perReplica    int
	byUser        map[string]int
	total         int
	retryAfterFor time.Duration
}

func newImageSends(perUser, perReplica int) *imageSends {
	return &imageSends{perUser: perUser, perReplica: perReplica, byUser: map[string]int{}, retryAfterFor: imageSendRetryAfter}
}

// take admits one send for user, or refuses with ErrTooManyImageSends.
// The release it returns must be called once the send is done.
func (c *imageSends) take(user string) (func(), error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byUser[user] >= c.perUser || c.total >= c.perReplica {
		return nil, ErrTooManyImageSends
	}
	c.byUser[user]++
	c.total++
	var once sync.Once
	return func() {
		once.Do(func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			c.total--
			if c.byUser[user]--; c.byUser[user] <= 0 {
				delete(c.byUser, user)
			}
		})
	}, nil
}
