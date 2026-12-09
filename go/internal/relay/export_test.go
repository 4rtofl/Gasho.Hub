package relay

// SetChannelForTests puts the Gasho server on a channel, and tells the pages and the gasho-daemons of the Beta
// features, as a change of the channel will (4rtofl/Gasho.Hub#119).
func (h *Hub) SetChannelForTests(channel string) {
	h.enqueue(func() error {
		h.channelForTests = channel
		return h.betaChanged()
	})
}
