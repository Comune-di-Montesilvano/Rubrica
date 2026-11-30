package database

import (
	"fmt"
	"time"
)

// ShortNumber: numero breve del centralino salvato in short_numbers (solo
// voci attive, riscritte a ogni sync PBX). Mai il numero reale chiamato:
// serve solo il codice da comporre. Usato solo dalla rubrica remota (via
// /api/cerca?gruppi=1&brevi=1).
type ShortNumber struct {
	PBXID int64
	Name  string
	Code  string
}

// ReplaceShortNumbers sostituisce l'intera tabella (il centralino è la
// fonte di verità), in una transazione.
func (db *DB) ReplaceShortNumbers(list []ShortNumber) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM short_numbers`); err != nil {
		return fmt.Errorf("svuotamento short_numbers: %w", err)
	}
	now := time.Now()
	for _, s := range list {
		if _, err := tx.Exec(`INSERT INTO short_numbers (pbx_id, name, code, updated_at) VALUES (?, ?, ?, ?)`,
			s.PBXID, s.Name, s.Code, now); err != nil {
			return fmt.Errorf("inserimento numero breve %d: %w", s.PBXID, err)
		}
	}
	return tx.Commit()
}

// ListShortNumbers: tutti i numeri brevi salvati, ordinati per nome.
func (db *DB) ListShortNumbers() ([]ShortNumber, error) {
	rows, err := db.Query(`SELECT pbx_id, name, code FROM short_numbers ORDER BY name, code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ShortNumber
	for rows.Next() {
		var s ShortNumber
		if err := rows.Scan(&s.PBXID, &s.Name, &s.Code); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ContactName: nome di un contatto non cancellato, per associare i numeri
// brevi del centralino alle persone (vedi pbx.MatchShortNumbers).
type ContactName struct {
	UID      string
	Name     string
	Disabled bool
}

// ListContactNames: tutti i contatti (qualunque source). I cancellati
// (usciti da AD/dal perimetro) sono restituiti come Disabled: il numero
// breve di chi non lavora più qui va escluso, non mostrato tra gli "Altri
// numeri" sotto il suo nome.
func (db *DB) ListContactNames() ([]ContactName, error) {
	rows, err := db.Query(`SELECT uid, display_name, (disabled != 0 OR deleted_at IS NOT NULL) FROM contacts`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ContactName
	for rows.Next() {
		var c ContactName
		if err := rows.Scan(&c.UID, &c.Name, &c.Disabled); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
