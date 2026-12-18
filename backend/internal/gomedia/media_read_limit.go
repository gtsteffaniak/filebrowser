package gomedia

// defaultMediaReadConcurrency caps simultaneous container reads (probe, duration,
// thumbnails) so directory metadata bursts do not open hundreds of files at once.
const defaultMediaReadConcurrency = 8

var mediaReadSem = make(chan struct{}, defaultMediaReadConcurrency)

func acquireMediaReadSlot() func() {
	mediaReadSem <- struct{}{}
	return func() { <-mediaReadSem }
}