package glm

func (lhs Vec3f) Cross(rhs Vec3f) Vec3f {
	return Vec3f{
		lhs.Y*rhs.Z - rhs.Y*lhs.Z,
		lhs.Z*rhs.X - rhs.Z*lhs.X,
		lhs.X*rhs.Y - rhs.X*lhs.Y,
	}
}

// AnyOrthonormalVector returns a unit vector orthogonal to this vector,
// which must be a unit vector too.
func (lhs Vec3f) AnyOrthonormalVector() Vec3f {
	// zero must have a sign too, or vectors in the xy plane divide by zero
	sign := float64(1)
	if lhs.Z < 0 {
		sign = -1
	}

	a := -1.0 / (sign + float64(lhs.Z))
	b := float64(lhs.X*lhs.Y) * a

	return Vec3f{
		float32(b),
		float32(sign + float64(lhs.Y*lhs.Y)*a),
		-lhs.Y,
	}
}
