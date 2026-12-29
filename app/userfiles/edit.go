package userfiles

import (
	"errors"
	"io/fs"
	"os"
)

// Editable is one of the player's own files as it is, for editing: nothing left out, unlike Read, since
// what is saved back must be the whole file. Only files under home/.
func (a Area) Editable(p string) (Text, error) {
	full, err := a.editable(p)
	if err != nil {
		return Text{}, err
	}
	b, err := os.ReadFile(full)
	if err != nil {
		return Text{}, errors.New("the file could not be read")
	}
	if len(b) > maxView || !isText(b) {
		return Text{}, errors.New("this file is too long or not text, so it cannot be edited here")
	}
	return Text{Text: string(b)}, nil
}

// Save writes text over a file of the player's that still holds was. false: it changed meanwhile.
func (a Area) Save(p, was, text string) (bool, error) {
	full, err := a.editable(p)
	if err != nil {
		return false, err
	}
	b, err := os.ReadFile(full)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && string(b) != was) {
		return false, nil
	}
	if err != nil {
		return false, errors.New("the file could not be read")
	}
	if len(text) > maxView {
		return false, errTooLarge
	}
	if err := writeFile(full, []byte(text)); err != nil {
		return false, errors.New("the file could not be saved")
	}
	return true, nil
}

func (a Area) editable(p string) (string, error) {
	top, _, err := clean(p)
	if err != nil {
		return "", err
	}
	if top != Home {
		return "", errors.New("this file is kept by the app and is not edited by hand")
	}
	full, st, err := a.find(p)
	if err != nil {
		return "", err
	}
	if st.IsDir() || secretName(st.Name()) {
		return "", errors.New("this file cannot be edited")
	}
	return full, nil
}
