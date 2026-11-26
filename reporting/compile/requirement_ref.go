package compile

// requireInputRef attaches a source identity where the requirement is raised.
// The existing sentence remains unchanged; consumers do not infer kinds or
// navigation targets from the wording.
func (c *compiler) requireInputRef(fs *fstep, kind, ref, member, what string) {
	c.requireInput(fs, what)
	in := &c.req.Inputs[len(c.req.Inputs)-1]
	in.Kind, in.Ref, in.Member = kind, ref, member
	if fs.s.Snapshot != nil {
		in.Source = fs.s.Snapshot.Source
		if files := c.in.Files[in.Source]; len(files) > 0 {
			in.File = files[0]
		}
	}
}
