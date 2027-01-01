package browser

const maxPendingMotion = 8

// Bound motion across shared pages to leave Chromium command capacity for
// discrete input, target preparation and other manager operations.
const maxProcessMotion = 32

// The socket worker submits motion in order. Waiting on each Chromium reply
// before admitting the next event makes render or network stalls delay later
// wheel movement. Bounded slots allow consecutive motion to be pipelined.
func (c *paneCommand) sendMotionLocked(cmd Command) {
	p := c.v.p
	if p.motionSlots == nil {
		p.motionSlots = make(chan struct{}, maxPendingMotion)
	}
	if c.child.motionSlots == nil {
		c.child.motionSlots = make(chan struct{}, maxProcessMotion)
	}
	if !c.claimMotionSlotLocked(p.motionSlots) {
		c.cancel()
		return
	}
	processSlots := c.child.motionSlots
	if !c.claimMotionSlotLocked(processSlots) {
		<-p.motionSlots
		c.cancel()
		return
	}
	release := func() {
		<-processSlots
		<-p.motionSlots
	}

	var response func(any) error
	var err error
	if c.currentLocked() && c.ctx.Err() == nil && c.request.Err() == nil {
		response, err = p.sendInputLocked(c.ctx, c.target.Session, cmd)
	}
	if response == nil {
		release()
		c.motionErrorLocked(err)
		c.cancel()
		return
	}
	go c.awaitMotion(response, release)
}

func (c *paneCommand) claimMotionSlotLocked(slots chan struct{}) bool {
	select {
	case slots <- struct{}{}:
		return true
	default:
	}
	p := c.v.p
	p.mu.Unlock()
	defer p.mu.Lock()
	select {
	case slots <- struct{}{}:
		return true
	case <-c.ctx.Done():
		return false
	}
}

func (c *paneCommand) awaitMotion(response func(any) error, release func()) {
	defer c.cancel()
	err := response(nil)
	release()
	if err != nil {
		p := c.v.p
		p.mu.Lock()
		defer p.mu.Unlock()
		c.motionErrorLocked(err)
	}
}

func (c *paneCommand) motionErrorLocked(err error) {
	if err != nil && c.currentLocked() && c.ctx.Err() == nil && c.request.Err() == nil {
		p := c.v.p
		p.state.Error = err.Error()
		p.notifyLocked()
	}
}
