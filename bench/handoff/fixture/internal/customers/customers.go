// Package customers holds customer records and finds them by id or email address.
package customers

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// Customer is one customer of the shop.
type Customer struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Email   string `json:"email"`
	Country string `json:"country"`
}

// Directory is the set of customers.
type Directory struct {
	byID    map[string]Customer
	byEmail map[string]string
}

// New makes a directory. Ids and email addresses (compared without case) must be unique.
func New(list ...Customer) (*Directory, error) {
	d := &Directory{byID: make(map[string]Customer), byEmail: make(map[string]string)}
	for _, c := range list {
		if c.ID == "" || c.Name == "" {
			return nil, fmt.Errorf("customers: record %+v needs an id and a name", c)
		}
		if _, dup := d.byID[c.ID]; dup {
			return nil, fmt.Errorf("customers: id %s appears twice", c.ID)
		}
		d.byID[c.ID] = c
		if c.Email != "" {
			key := strings.ToLower(c.Email)
			if other, dup := d.byEmail[key]; dup {
				return nil, fmt.Errorf("customers: %s and %s share the email address %s", other, c.ID, c.Email)
			}
			d.byEmail[key] = c.ID
		}
	}
	return d, nil
}

// Load reads a JSON array of customers from a file.
func Load(path string) (*Directory, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("customers: %w", err)
	}
	var list []Customer
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("customers: %w", err)
	}
	return New(list...)
}

// Lookup finds a customer by id.
func (d *Directory) Lookup(id string) (Customer, bool) {
	c, ok := d.byID[id]
	return c, ok
}

// ByEmail finds a customer by email address, ignoring case.
func (d *Directory) ByEmail(email string) (Customer, bool) {
	id, ok := d.byEmail[strings.ToLower(strings.TrimSpace(email))]
	if !ok {
		return Customer{}, false
	}
	return d.byID[id], true
}
